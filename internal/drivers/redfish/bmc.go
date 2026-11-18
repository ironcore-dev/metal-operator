// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"context"
	"fmt"
	"slices"
	"time"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/ptrs"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"
	corev1 "k8s.io/api/core/v1"
	k8sclient "sigs.k8s.io/controller-runtime/pkg/client"
)

func decodeBMCSecretCredentials(secret *corev1.Secret) (username, password string, err error) {
	// TODO: use constants for secret keys
	usernameData, ok := secret.Data[metalv1alpha1.BMCSecretUsernameKey]
	if !ok {
		return "", "", fmt.Errorf("bmc secret %s has no username at %s", secret.Name, metalv1alpha1.BMCSecretUsernameKey)
	}

	passwordData, ok := secret.Data[metalv1alpha1.BMCSecretPasswordKey]
	if !ok {
		return "", "", fmt.Errorf("bmc secret %s has no password at %s", secret.Name, metalv1alpha1.BMCSecretPasswordKey)
	}

	return string(usernameData), string(passwordData), nil
}

func getBMCCredentials(ctx context.Context, c k8sclient.Client, secretKey k8sclient.ObjectKey) (username, password string, err error) {
	secret := &corev1.Secret{}
	if err := c.Get(ctx, secretKey, secret); err != nil {
		return "", "", fmt.Errorf("getting bmc secret: %w", err)
	}
	return decodeBMCSecretCredentials(secret)
}

func DialDataFromServer(ctx context.Context, c k8sclient.Client, server *metalv1alpha1.Server) (addr string, opts DialOptions, err error) {
	bmc := server.Spec.BMC
	if bmc == nil {
		return "", DialOptions{}, fmt.Errorf("not a bmc server")
	}

	switch {
	case bmc.Redfish != nil:
		redfish := bmc.Redfish
		if credsRef := redfish.CredentialsRef; credsRef != nil {
			secretKey := k8sclient.ObjectKey{Namespace: credsRef.Namespace, Name: credsRef.Name}
			username, password, err := getBMCCredentials(ctx, c, secretKey)
			if err != nil {
				return "", DialOptions{}, fmt.Errorf("getting bmc credentials: %w", err)
			}

			opts.Username = username
			opts.Password = password
		}

		return redfish.Address, opts, nil
	default:
		return "", DialOptions{}, fmt.Errorf("not a redfish server")
	}
}

func SystemForServer(ctx context.Context, c Client, srv *metalv1alpha1.Server) (*schemas.ComputerSystem, error) {
	systems, err := c.Systems(ctx)
	if err != nil {
		return nil, fmt.Errorf("getting systems: %w", err)
	}

	for _, s := range systems {
		if s.ID == srv.Spec.SystemUUID {
			return s, nil
		}
	}
	return nil, fmt.Errorf("system %q not found", srv.Spec.SystemUUID)
}

func SetEntityClientContext(ctx context.Context, obj schemas.SchemaObject) {
	c := obj.GetClient()
	if apiClient, ok := c.(*gofish.APIClient); ok {
		obj.SetClient(apiClient.WithContext(ctx))
	}
}

func ConnectToSystem(ctx context.Context, c k8sclient.Client, d Dialer, server *metalv1alpha1.Server) (*schemas.ComputerSystem, Client, error) {
	addr, opts, err := DialDataFromServer(ctx, c, server)
	if err != nil {
		return nil, nil, err
	}

	bmcClient, err := d.Dial(ctx, addr, opts)
	if err != nil {
		return nil, nil, err
	}

	system, err := SystemForServer(ctx, bmcClient, server)
	if err != nil {
		_ = bmcClient.Close()
		return nil, nil, err
	}

	return system, bmcClient, nil
}

func FindVirtualMediaByType(
	ctx context.Context,
	system *schemas.ComputerSystem,
	acceptMediaTypes ...schemas.VirtualMediaType,
) (*schemas.VirtualMedia, error) {
	SetEntityClientContext(ctx, system)

	vms, err := system.VirtualMedia()
	if err != nil {
		return nil, fmt.Errorf("getting virtual media list: %w", err)
	}
	for _, v := range vms {
		for _, mt := range v.MediaTypes {
			if slices.Contains(acceptMediaTypes, mt) {
				return v, nil
			}
		}
	}
	return nil, nil
}

func MonitorToTaskResult(mon *schemas.TaskMonitorInfo, defaultPollDuration time.Duration) task.Result {
	switch {
	// According to redfish spec, a result w/o monitor indicates the action has happened successfully.
	case mon == nil:
		return task.Result{}
	// If the monitor specifies a mark to retry after, use that.
	case !mon.RetryAfter.IsZero():
		return task.Result{RetryAfter: time.Until(mon.RetryAfter)}
	// Otherwise, stick to polling with a given default duration.
	default:
		return task.Result{RetryAfter: defaultPollDuration}
	}
}

func SetVirtualMedia(ctx context.Context, vm *schemas.VirtualMedia, image string, pollDuration time.Duration) (task.Result, error) {
	SetEntityClientContext(ctx, vm)
	if vm.Image == image && ptrs.DerefOrZero(vm.Inserted) && !ptrs.DerefOrZero(vm.WriteProtected) {
		return task.Result{}, nil
	}

	if ptrs.DerefOrZero(vm.Inserted) {
		mon, err := vm.EjectMedia()
		if err != nil {
			return task.Result{}, fmt.Errorf("ejecting media: %w", err)
		}
		if mon != nil {
			return MonitorToTaskResult(mon, pollDuration), nil
		}
	}

	mon, err := vm.InsertMedia(&schemas.VirtualMediaInsertMediaParameters{
		Image:          image,
		Inserted:       new(true),
		WriteProtected: new(false),
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("inserting media: %w", err)
	}
	return MonitorToTaskResult(mon, pollDuration), nil
}

func EjectVirtualMedia(ctx context.Context, vm *schemas.VirtualMedia, pollDuration time.Duration) (task.Result, error) {
	if !ptrs.DerefOrZero(vm.Inserted) {
		return task.Result{}, nil
	}

	SetEntityClientContext(ctx, vm)
	mon, err := vm.EjectMedia()
	if err != nil {
		return task.Result{}, fmt.Errorf("ejecting media: %w", err)
	}
	return MonitorToTaskResult(mon, pollDuration), nil
}
