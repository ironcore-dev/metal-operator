// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/task"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type ServerPowerControl struct {
	client.Client
}

func (c *ServerPowerControl) Reboot(ctx context.Context, server *metalv1alpha1.Server) error {
	var refresh bool
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current := server
		if refresh {
			current = current.DeepCopy()
			if err := c.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
				return fmt.Errorf("refreshing server: %w", err)
			}
		}

		op, ok := current.Annotations[metalv1alpha1.OperationAnnotation]
		if ok {
			if op == metalv1alpha1.OperationAnnotationReboot {
				return nil
			}
			return fmt.Errorf("another operation (%q) is pending", op)
		}

		base := current.DeepCopy()
		metav1.SetMetaDataAnnotation(&current.ObjectMeta, metalv1alpha1.OperationAnnotation, metalv1alpha1.OperationAnnotationReboot)
		if err := c.Patch(ctx, current, client.MergeFromWithOptions(base, &client.MergeFromWithOptimisticLock{})); err != nil {
			return fmt.Errorf("patching server: %w", err)
		}

		metav1.SetMetaDataAnnotation(&server.ObjectMeta, metalv1alpha1.OperationAnnotation, metalv1alpha1.OperationAnnotationReboot)
		return nil
	})
}

func (c *ServerPowerControl) ApplyPower(ctx context.Context, server *metalv1alpha1.Server, powerState bool, mutate func() error) (task.Result, error) {
	power := metalv1alpha1.PowerOff
	if powerState {
		power = metalv1alpha1.PowerOn
	}

	if server.Spec.Power != power {
		if mutate != nil {
			if err := mutate(); err != nil {
				return task.Result{}, err
			}
		}

		base := server.DeepCopy()
		server.Spec.Power = power
		if err := c.Patch(ctx, server, client.MergeFromWithOptions(base, &client.MergeFromWithOptimisticLock{})); err != nil {
			return task.Result{}, fmt.Errorf("patching server: %w", err)
		}
	}

	powerStatus := metalv1alpha1.PowerStateOff
	if powerState {
		powerStatus = metalv1alpha1.PowerStateOn
	}

	if server.Status.ObservedGeneration != server.Generation || server.Status.Power != powerStatus {
		return task.Result{Pending: true}, nil
	}
	return task.Result{}, nil
}
