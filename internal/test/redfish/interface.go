// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"context"

	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

type Service interface {
	UUID() string
	ListSystems(ctx context.Context) ([]System, error)
	GetSystem(ctx context.Context, id string) (System, error)
}

type System interface {
	ID() string
	Name() string

	Status(ctx context.Context) (SystemStatus, error)

	SetBoot(ctx context.Context, boot api.Boot) error

	Reset(ctx context.Context, resetType api.ResetType) error

	GetMedia(ctx context.Context, mid string) (Media, error)
	ListMedia(ctx context.Context) ([]Media, error)
}

type SystemStatus struct {
	AllowedResetTypes []api.ResetType
	PowerState        api.PowerState
	Boot              api.Boot
}

type Media interface {
	ID() string
	Name() string

	Status(ctx context.Context) (MediaStatus, error)
	Insert(ctx context.Context, req api.InsertMediaRequest) error
	Eject(ctx context.Context) error
}

type MediaStatus struct {
	MediaTypes     []api.VirtualMediaType
	Image          string
	Inserted       bool
	WriteProtected bool
	ConnectedVia   string
}
