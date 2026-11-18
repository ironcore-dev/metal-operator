// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
)

type AgentConfig struct {
	Metadata    boot.ServerClaimMetadata
	ImageRef    string
	ConfigDrive *AgentConfigDriveConfig
}

type AgentConfigDriveConfig struct {
	Hostname string
	UserData []byte
	Network  boot.Network
}

type AgentSpec struct {
	Handle    any
	ImageRef  string
	Cmdline   string
	Args      string
	OSRelease string
	Hostname  string
	UserData  []byte
}

type AgentProvider interface {
	Provision(ctx context.Context, server *metalv1alpha1.Server, records Records, spec AgentConfig) (*AgentSpec, task.Result, error)
	CheckCompleted(ctx context.Context, handle any) (task.Result, error)
	Cleanup(ctx context.Context, server *metalv1alpha1.Server, namespacedName types.NamespacedName) (task.Result, error)
}
