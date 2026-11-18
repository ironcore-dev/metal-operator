// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"fmt"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
)

var _ deploy.AgentProvider = (*FakeAgentProvider)(nil)

type FakeAgentProvision struct {
	Records deploy.Records
	Config  deploy.AgentConfig
}

type FakeAgentSpec struct {
	ImageRef  string
	Cmdline   string
	Args      string
	OSRelease string
	Hostname  string
	UserData  []byte
}

type FakeProvisionHandle struct {
	ServerName           string
	ServerClaimNamespace string
	ServerClaimName      string
}

func (h FakeProvisionHandle) String() string {
	return fmt.Sprintf("%s/%s/%s", h.ServerName, h.ServerClaimNamespace, h.ServerClaimName)
}

type FakeAgentProvider struct {
	sync.Mutex

	Specs       map[string]*FakeAgentSpec
	Provisions  map[string]*FakeAgentProvision
	Completions map[FakeProvisionHandle]task.Result
}

func NewFakeAgentProvider() *FakeAgentProvider {
	return &FakeAgentProvider{
		Specs:       make(map[string]*FakeAgentSpec),
		Provisions:  make(map[string]*FakeAgentProvision),
		Completions: make(map[FakeProvisionHandle]task.Result),
	}
}

func (p *FakeAgentProvider) Provision(
	_ context.Context,
	server *metalv1alpha1.Server,
	records deploy.Records,
	cfg deploy.AgentConfig,
) (*deploy.AgentSpec, task.Result, error) {
	p.Lock()
	defer p.Unlock()

	spec, ok := p.Specs[server.Name]
	if !ok {
		return nil, task.Result{}, fmt.Errorf("unknown server %q", server.Name)
	}

	p.Provisions[server.Name] = &FakeAgentProvision{
		Records: records,
		Config:  cfg,
	}

	return &deploy.AgentSpec{
		Handle: FakeProvisionHandle{
			ServerName:           server.Name,
			ServerClaimNamespace: cfg.Metadata.Namespace,
			ServerClaimName:      cfg.Metadata.Name,
		},
		ImageRef:  spec.ImageRef,
		Cmdline:   spec.Cmdline,
		Args:      spec.Args,
		OSRelease: spec.OSRelease,
		Hostname:  spec.Hostname,
		UserData:  spec.UserData,
	}, task.Result{}, nil
}

func (p *FakeAgentProvider) CheckCompleted(_ context.Context, handle any) (task.Result, error) {
	p.Lock()
	defer p.Unlock()

	h, ok := handle.(FakeProvisionHandle)
	if !ok {
		return task.Result{}, fmt.Errorf("expected %T, got %T", h, handle)
	}

	res, ok := p.Completions[h]
	if !ok {
		return task.Result{}, fmt.Errorf("unknown handle %q", h)
	}
	return res, nil
}

func (p *FakeAgentProvider) Cleanup(
	_ context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	p.Lock()
	defer p.Unlock()

	delete(p.Provisions, server.Name)
	return task.Result{}, nil
}
