// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
)

type FakeDirectDeployer struct {
	sync.Mutex

	Deployments map[string]*FakeDirectDeployment
}

type FakeDirectDeployment struct {
	Markers deploy.Markers
	Config  deploy.DirectConfig
}

func NewFakeDirectDeployer() *FakeDirectDeployer {
	return &FakeDirectDeployer{
		Deployments: make(map[string]*FakeDirectDeployment),
	}
}

func (d *FakeDirectDeployer) Deploy(
	_ context.Context,
	server *metalv1alpha1.Server,
	markers deploy.Markers,
	cfg deploy.DirectConfig,
) (task.Result, error) {
	d.Lock()
	defer d.Unlock()

	d.Deployments[server.Name] = &FakeDirectDeployment{
		Markers: markers,
		Config:  cfg,
	}

	return task.Result{}, nil
}

func (d *FakeDirectDeployer) Cleanup(
	_ context.Context,
	server *metalv1alpha1.Server,
	nn types.NamespacedName,
) (task.Result, error) {
	d.Lock()
	defer d.Unlock()

	delete(d.Deployments, server.Name)
	return task.Result{}, nil
}

func (d *FakeDirectDeployer) DeploymentOf(server string) func() *FakeDirectDeployment {
	return func() *FakeDirectDeployment {
		d.Lock()
		defer d.Unlock()
		return d.Deployments[server]
	}
}

type FakeDiskDeployer struct{}

func NewFakeDiskDeployer() *FakeDiskDeployer {
	return &FakeDiskDeployer{}
}

func (d *FakeDiskDeployer) Deploy(
	ctx context.Context,
	server *metalv1alpha1.Server,
	records deploy.Records,
	cfg deploy.DiskConfig,
) (task.Result, error) {
	return task.Result{}, nil
}

func (d *FakeDiskDeployer) Cleanup(
	ctx context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	return task.Result{}, nil
}
