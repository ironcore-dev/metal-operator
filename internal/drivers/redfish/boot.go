// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"context"
	"fmt"
	"time"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/ptrs"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"github.com/stmcginnis/gofish/schemas"
	"oras.land/oras-go/v2/errdef"
	k8sclient "sigs.k8s.io/controller-runtime/pkg/client"
)

type TargetControl struct {
	client       k8sclient.Client
	pollDuration time.Duration
	dialer       Dialer
}

func NewBootControl(client k8sclient.Client, dialer Dialer) *TargetControl {
	return &TargetControl{
		client: client,
		dialer: dialer,
	}
}

var _ boot.ImperativeTargetControl = (*TargetControl)(nil)

func (r *TargetControl) HasTarget(ctx context.Context, server *metalv1alpha1.Server, target boot.Target) (bool, error) {
	system, bmcClient, err := ConnectToSystem(ctx, r.client, r.dialer, server)
	if err != nil {
		return false, err
	}
	defer func() { _ = bmcClient.Close() }()

	return r.hasTarget(ctx, system, target)
}

func (r *TargetControl) hasTarget(ctx context.Context, system *schemas.ComputerSystem, target boot.Target) (bool, error) {
	switch target := target.(type) {
	case *boot.ISOImage:
		return r.hasVirtualMediaCDTarget(ctx, system, target)
	case *boot.EFIImage:
		return r.hasHTTPTarget(ctx, system, target)
	case *boot.PXE:
		return r.hasPXETarget(ctx, system, target)
	case *boot.LocalDiskTarget:
		return r.hasLocalDiskTarget(ctx, system, target)
	default:
		return false, fmt.Errorf("target type %T: %w", target, errdef.ErrUnsupported)
	}
}

func isContinuousCDBoot(b *schemas.Boot) bool {
	return b.BootSourceOverrideEnabled == schemas.ContinuousBootSourceOverrideEnabled &&
		b.BootSourceOverrideTarget == schemas.CdBootSource
}

func (r *TargetControl) hasVirtualMediaCDTarget(ctx context.Context, system *schemas.ComputerSystem, target *boot.ISOImage) (bool, error) {
	if !isContinuousCDBoot(&system.Boot) {
		return false, nil
	}

	vm, err := FindVirtualMediaByType(ctx, system, schemas.CDVirtualMediaType, schemas.DVDVirtualMediaType)
	if err != nil {
		return false, fmt.Errorf("finding virtual media: %w", err)
	}
	if vm == nil {
		return false, fmt.Errorf("no cd / dvd virtual media found")
	}

	image := target.URI.String()
	return vm.Image == image && ptrs.DerefOrZero(vm.Inserted) && !ptrs.DerefOrZero(vm.WriteProtected), nil
}

func isContinuousHTTPBoot(b *schemas.Boot, httpBootURI string) bool {
	return b.BootSourceOverrideEnabled == schemas.ContinuousBootSourceOverrideEnabled &&
		b.BootSourceOverrideTarget == schemas.UefiHTTPBootSource &&
		b.HTTPBootURI != nil && *b.HTTPBootURI == httpBootURI
}

func (r *TargetControl) hasHTTPTarget(_ context.Context, system *schemas.ComputerSystem, target *boot.EFIImage) (bool, error) {
	httpBootURI := target.URI.String()
	return isContinuousHTTPBoot(&system.Boot, httpBootURI), nil
}

func isContinuousPXEBoot(b *schemas.Boot) bool {
	return b.BootSourceOverrideEnabled == schemas.ContinuousBootSourceOverrideEnabled &&
		b.BootSourceOverrideTarget == schemas.PxeBootSource
}

func (r *TargetControl) hasPXETarget(_ context.Context, system *schemas.ComputerSystem, _ *boot.PXE) (bool, error) {
	return isContinuousPXEBoot(&system.Boot), nil
}

func isContinuousUEFIShellBoot(b *schemas.Boot) bool {
	return b.BootSourceOverrideEnabled == schemas.ContinuousBootSourceOverrideEnabled &&
		b.BootSourceOverrideTarget == schemas.UefiShellBootSource
}

func isContinuousHDDBoot(b *schemas.Boot) bool {
	return b.BootSourceOverrideEnabled == schemas.ContinuousBootSourceOverrideEnabled &&
		b.BootSourceOverrideTarget == schemas.HddBootSource
}

func (r *TargetControl) hasLocalDiskTarget(_ context.Context, system *schemas.ComputerSystem, _ *boot.LocalDiskTarget) (bool, error) {
	return isContinuousHDDBoot(&system.Boot), nil
}

func (r *TargetControl) setLocalDiskTarget(_ context.Context, system *schemas.ComputerSystem, _ *boot.LocalDiskTarget) (task.Result, error) {
	if isContinuousHDDBoot(&system.Boot) {
		return task.Result{}, nil
	}
	if err := system.SetBoot(&schemas.Boot{
		BootSourceOverrideEnabled: schemas.ContinuousBootSourceOverrideEnabled,
		BootSourceOverrideTarget:  schemas.HddBootSource,
	}); err != nil {
		return task.Result{}, fmt.Errorf("setting boot: %w", err)
	}
	return task.Result{}, nil
}

func (r *TargetControl) setISOImageTarget(
	ctx context.Context,
	system *schemas.ComputerSystem,
	target *boot.ISOImage,
) (task.Result, error) {
	vm, err := FindVirtualMediaByType(ctx, system, schemas.CDVirtualMediaType, schemas.DVDVirtualMediaType)
	if err != nil {
		return task.Result{}, fmt.Errorf("finding virtual media: %w", err)
	}
	if vm == nil {
		return task.Result{}, fmt.Errorf("no cd / dvd virtual media found")
	}

	res, err := SetVirtualMedia(ctx, vm, target.URI.String(), r.pollDuration)
	if err != nil {
		return task.Result{}, fmt.Errorf("setting virtual media: %w", err)
	}
	if !res.Done() {
		return res, nil
	}
	if isContinuousCDBoot(&system.Boot) {
		return task.Result{}, nil
	}

	if err := system.SetBoot(&schemas.Boot{
		BootSourceOverrideEnabled: schemas.ContinuousBootSourceOverrideEnabled,
		BootSourceOverrideTarget:  schemas.CdBootSource,
	}); err != nil {
		return task.Result{}, fmt.Errorf("setting boot: %w", err)
	}
	return task.Result{}, nil
}

func (r *TargetControl) setEFIImageTarget(_ context.Context, system *schemas.ComputerSystem, target *boot.EFIImage) (task.Result, error) {
	httpBootURI := target.URI.String()

	if isContinuousHTTPBoot(&system.Boot, httpBootURI) {
		return task.Result{}, nil
	}

	if err := system.SetBoot(&schemas.Boot{
		BootSourceOverrideEnabled: schemas.ContinuousBootSourceOverrideEnabled,
		BootSourceOverrideTarget:  schemas.UefiHTTPBootSource,
		HTTPBootURI:               &httpBootURI,
	}); err != nil {
		return task.Result{}, fmt.Errorf("setting boot: %w", err)
	}
	return task.Result{}, nil
}

func (r *TargetControl) setPXETarget(_ context.Context, system *schemas.ComputerSystem, _ *boot.PXE) (task.Result, error) {
	if isContinuousPXEBoot(&system.Boot) {
		return task.Result{}, nil
	}
	if err := system.SetBoot(&schemas.Boot{
		BootSourceOverrideEnabled: schemas.ContinuousBootSourceOverrideEnabled,
		BootSourceOverrideTarget:  schemas.PxeBootSource,
	}); err != nil {
		return task.Result{}, fmt.Errorf("setting boot: %w", err)
	}
	return task.Result{}, nil
}

func (r *TargetControl) setBootUEFIShell(_ context.Context, system *schemas.ComputerSystem) (task.Result, error) {
	if isContinuousUEFIShellBoot(&system.Boot) {
		return task.Result{}, nil
	}
	if err := system.SetBoot(&schemas.Boot{
		BootSourceOverrideEnabled: schemas.ContinuousBootSourceOverrideEnabled,
		BootSourceOverrideTarget:  schemas.UefiShellBootSource, // TODO: Also handle non-UEFI here
	}); err != nil {
		return task.Result{}, fmt.Errorf("setting boot: %w", err)
	}
	return task.Result{}, nil
}

func (r *TargetControl) setTarget(
	ctx context.Context,
	system *schemas.ComputerSystem,
	target boot.Target,
) (task.Result, error) {
	switch target := target.(type) {
	case *boot.ISOImage:
		return r.setISOImageTarget(ctx, system, target)
	case *boot.EFIImage:
		return r.setEFIImageTarget(ctx, system, target)
	case *boot.PXE:
		return r.setPXETarget(ctx, system, target)
	case *boot.LocalDiskTarget:
		return r.setLocalDiskTarget(ctx, system, target)
	default:
		return task.Result{}, fmt.Errorf("%w target type: %T", errdef.ErrUnsupported, target)
	}
}

func (r *TargetControl) SetTarget(
	ctx context.Context,
	server *metalv1alpha1.Server,
	target boot.Target,
) (task.Result, error) {
	system, bmcClient, err := ConnectToSystem(ctx, r.client, r.dialer, server)
	if err != nil {
		return task.Result{}, err
	}
	defer func() { _ = bmcClient.Close() }()

	res, err := r.setTarget(ctx, system, target)
	if err != nil {
		return task.Result{}, err
	}
	return res, nil
}

func (r *TargetControl) DeleteTarget(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) {
	system, bmcClient, err := ConnectToSystem(ctx, r.client, r.dialer, server)
	if err != nil {
		return task.Result{}, err
	}
	defer func() { _ = bmcClient.Close() }()

	// ISO targets are attached as CD / DVD virtual media; detach them so the server doesn't keep
	// referencing an image that is about to be cleaned up.
	vm, err := FindVirtualMediaByType(ctx, system, schemas.CDVirtualMediaType, schemas.DVDVirtualMediaType)
	if err != nil {
		return task.Result{}, fmt.Errorf("finding virtual media: %w", err)
	}
	if vm != nil {
		res, err := EjectVirtualMedia(ctx, vm, r.pollDuration)
		if err != nil {
			return task.Result{}, fmt.Errorf("ejecting virtual media: %w", err)
		}
		if !res.Done() {
			return res, nil
		}
	}

	return r.setBootUEFIShell(ctx, system)
}
