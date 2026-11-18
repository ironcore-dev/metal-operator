// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"fmt"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

type DiskConfig struct {
	Metadata boot.ServerClaimMetadata
	ImageRef string
	Hostname string
	UserData []byte
}

type DefaultDiskDeployer struct {
	networkProvider boot.NetworkProvider

	targetControl boot.TargetControl
	powerControl  boot.PowerControl

	directDeployer DirectDeployer
	agentProvider  AgentProvider
}

type DiskDeployerOptions struct {
	NetworkProvider boot.NetworkProvider

	TargetControl boot.TargetControl
	PowerControl  boot.PowerControl

	DirectDeployer DirectDeployer
	AgentProvider  AgentProvider
}

func NewDiskDeployer(opts DiskDeployerOptions) *DefaultDiskDeployer {
	return &DefaultDiskDeployer{
		networkProvider: opts.NetworkProvider,
		targetControl:   opts.TargetControl,
		powerControl:    opts.PowerControl,
		directDeployer:  opts.DirectDeployer,
		agentProvider:   opts.AgentProvider,
	}
}

func (d *DefaultDiskDeployer) provision(
	ctx context.Context,
	server *metalv1alpha1.Server,
	records Records,
	cfg DiskConfig,
) (task.Result, error) {
	log := logf.FromContext(ctx)

	var network boot.Network
	if d.networkProvider != nil {
		log.V(5).Info("Provisioning network")
		networkConfig := boot.NetworkConfig{Metadata: cfg.Metadata}
		provisioned, res, err := d.networkProvider.ProvisionNetwork(ctx, server, networkConfig)
		if err != nil {
			return task.Result{}, fmt.Errorf("provisioning network: %w", err)
		}
		if !res.Done() {
			return res, nil
		}

		network = provisioned
	}

	log.V(5).Info("Provisioning agent")
	agentSpec, res, err := d.agentProvider.Provision(ctx, server, records, AgentConfig{
		Metadata: cfg.Metadata,
		ImageRef: cfg.ImageRef,
		ConfigDrive: &AgentConfigDriveConfig{
			Hostname: cfg.Hostname,
			UserData: cfg.UserData,
			Network:  network,
		},
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("provisioning agent: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	log.V(5).Info("Deploying agent")
	res, err = d.directDeployer.Deploy(ctx, server, records, DirectConfig{
		Metadata:  cfg.Metadata,
		ImageRef:  agentSpec.ImageRef,
		UserData:  agentSpec.UserData,
		Hostname:  agentSpec.Hostname,
		Cmdline:   agentSpec.Cmdline,
		Args:      agentSpec.Args,
		OSRelease: agentSpec.OSRelease,
	})
	if err != nil {
		return res, fmt.Errorf("deploying agent: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	res, err = d.powerControl.ApplyPower(ctx, server, true, func() error {
		log.V(1).Info("Issuing server power-on")
		return nil
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("powering on server: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	log.V(5).Info("Checking agent completion")
	return d.agentProvider.CheckCompleted(ctx, agentSpec.Handle)
}

func (d *DefaultDiskDeployer) cleanupAgent(
	ctx context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	log := logf.FromContext(ctx)

	log.V(1).Info("Cleaning up agent deployment")
	res, err := d.directDeployer.Cleanup(ctx, server, namespacedName)
	if err != nil {
		return task.Result{}, fmt.Errorf("cleaning up agent deployment: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	log.V(1).Info("Cleaning up agent provider")
	res, err = d.agentProvider.Cleanup(ctx, server, namespacedName)
	if err != nil {
		return task.Result{}, fmt.Errorf("cleaning up agent provider: %w", err)
	}
	return res, nil
}

func (d *DefaultDiskDeployer) Deploy(
	ctx context.Context,
	server *metalv1alpha1.Server,
	records Records,
	cfg DiskConfig,
) (task.Result, error) {
	log := logf.FromContext(ctx)

	provisioned := records.MarkerExists(metalv1alpha1.MarkerProvisioned)
	if !provisioned {
		res, err := d.provision(ctx, server, records, cfg)
		if err != nil {
			return task.Result{}, fmt.Errorf("provisioning: %w", err)
		}
		if !res.Done() {
			return res, nil
		}

		log.V(1).Info("Marking reboot required & server provisioned")
		if err := records.UpdateMarkers(ctx,
			AddMarker(metalv1alpha1.MarkerBooted),
			AddMarker(metalv1alpha1.MarkerProvisioned),
		); err != nil {
			return task.Result{}, fmt.Errorf("updating markers: %w", err)
		}
	}
	res, err := d.cleanupAgent(ctx, server, types.NamespacedName{
		Namespace: cfg.Metadata.Namespace,
		Name:      cfg.Metadata.Name,
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("cleaning up agent: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	res, err = d.targetControl.ApplyTarget(ctx, server, &boot.LocalDiskTarget{}, func() error {
		log.V(1).Info("Updated server target")
		return nil
	})
	if err != nil {
		return task.Result{}, fmt.Errorf("applying target: %w", err)
	}
	if !res.Done() {
		return res, nil
	}

	didReboot := records.MarkerExists(metalv1alpha1.MarkerDiskRebooted)
	if !didReboot {
		log.V(1).Info("Issuing reboot")
		if err := d.powerControl.Reboot(ctx, server); err != nil {
			return task.Result{}, fmt.Errorf("rebooting server: %w", err)
		}

		if err := records.UpdateMarkers(ctx, AddMarker(metalv1alpha1.MarkerDiskRebooted)); err != nil {
			return task.Result{}, fmt.Errorf("updating markers: %w", err)
		}
	}
	return task.Result{}, nil
}

func (d *DefaultDiskDeployer) Cleanup(
	ctx context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	res, err := d.cleanupAgent(ctx, server, namespacedName)
	if err != nil {
		return task.Result{}, fmt.Errorf("cleaning up agent: %w", err)
	}
	if !res.Done() {
		return res, nil
	}
	if d.networkProvider != nil {
		res, err = d.networkProvider.CleanupNetwork(ctx, server, namespacedName)
		if err != nil {
			return task.Result{}, fmt.Errorf("cleaning up network: %w", err)
		}
		if !res.Done() {
			return res, nil
		}
	}
	return task.Result{}, nil
}

type DiskDeployer interface {
	Deploy(ctx context.Context, server *metalv1alpha1.Server, records Records, cfg DiskConfig) (task.Result, error)
	Cleanup(ctx context.Context, server *metalv1alpha1.Server, namespacedName types.NamespacedName) (task.Result, error)
}
