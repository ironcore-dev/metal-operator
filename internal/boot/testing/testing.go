// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
)

type FakeNetwork struct {
	boot.Network
	Config boot.NetworkConfig
}

type FakeNetworkProvider struct {
	sync.Mutex

	Networks map[string]*FakeNetwork
}

func NewFakeNetworkProvider() *FakeNetworkProvider {
	return &FakeNetworkProvider{
		Networks: make(map[string]*FakeNetwork),
	}
}

func (p *FakeNetworkProvider) ProvisionNetwork(
	_ context.Context,
	server *metalv1alpha1.Server,
	config boot.NetworkConfig,
) (boot.Network, task.Result, error) {
	p.Lock()
	defer p.Unlock()

	network := &FakeNetwork{Config: config}
	p.Networks[server.Name] = network
	return network, task.Result{}, nil
}

func (p *FakeNetworkProvider) CleanupNetwork(
	_ context.Context,
	server *metalv1alpha1.Server,
	nn types.NamespacedName,
) (task.Result, error) {
	p.Lock()
	defer p.Unlock()

	delete(p.Networks, server.Name)
	return task.Result{}, nil
}

type FakeConfigDrive struct {
	boot.ConfigDrive
	Config boot.ConfigDriveConfig
}

type FakeConfigDriveProvider struct {
	sync.Mutex

	ConfigDrives map[string]*FakeConfigDrive
}

func NewFakeConfigDriveProvider() *FakeConfigDriveProvider {
	return &FakeConfigDriveProvider{
		ConfigDrives: make(map[string]*FakeConfigDrive),
	}
}

func (p *FakeConfigDriveProvider) ProvisionConfigDrive(
	ctx context.Context,
	server *metalv1alpha1.Server,
	cfg boot.ConfigDriveConfig,
) (boot.ConfigDrive, task.Result, error) {
	p.Lock()
	defer p.Unlock()

	configDrive := &FakeConfigDrive{Config: cfg}
	p.ConfigDrives[server.Name] = configDrive
	return configDrive, task.Result{}, nil
}

func (p *FakeConfigDriveProvider) CleanupConfigDrive(
	ctx context.Context,
	server *metalv1alpha1.Server,
	nn types.NamespacedName,
) (task.Result, error) {
	p.Lock()
	defer p.Unlock()

	delete(p.ConfigDrives, server.Name)
	return task.Result{}, nil
}

type FakeTarget struct {
	boot.Target
	Config boot.TargetConfig
}

type FakeTargetProvider struct {
	sync.Mutex

	Targets map[string]*FakeTarget
}

func NewFakeTargetProvider() *FakeTargetProvider {
	return &FakeTargetProvider{
		Targets: make(map[string]*FakeTarget),
	}
}

func (p *FakeTargetProvider) ProvisionTarget(
	ctx context.Context,
	server *metalv1alpha1.Server,
	config boot.TargetConfig,
) (boot.Target, task.Result, error) {
	p.Lock()
	defer p.Unlock()

	target := &FakeTarget{Config: config}
	p.Targets[server.Name] = target
	return target, task.Result{}, nil
}

func (p *FakeTargetProvider) CleanupTarget(
	ctx context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	p.Lock()
	defer p.Unlock()

	delete(p.Targets, server.Name)
	return task.Result{}, nil
}
