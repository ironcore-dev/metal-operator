// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package hypervisor

import (
	"context"
	"errors"

	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

var (
	ErrNotFound = errors.New("not found")
)

type MachineConfig struct {
	// UUID is the UUID of the machine.
	UUID string

	// Architecture of the machine to create.
	// Defaults to the host architecture.
	Architecture string

	// MemorySizeMB for the machine to have.
	// Defaults to 2GiB.
	MemorySizeMB int

	// DNSServer instructs to use the specified DNS server
	// address for the machine.
	// If empty, default hypervisor DNS settings will be used.
	DNSServer string

	// TFTPDir is a directory that will be made available to the
	// machine when booting up via DHCP option 66.
	TFTPDir string

	// BootFile is the boot file for the machine to boot from.
	// Must be relative to TFTPDir.
	BootFile string

	// Disks to attach to the machine.
	Disks []DiskConfig

	// DiscDrives to attach to the machine.
	DiscDrives []DiscDriveConfig

	// USBDrives to attach to the machine.
	USBDrives []USBDriveConfig
}

type DiskConfig struct {
	Name   string
	SizeMB int64
}

type NetworkDeviceConfig struct {
	Name       string
	StreamAddr string
}

type DiscDriveConfig struct {
	Name string
}

type USBDriveConfig struct {
	Name string
}

type Hypervisor interface {
	Create(ctx context.Context, spec MachineConfig) (Machine, error)
	Close() error
}

type Machine interface {
	// Reset resets the machine.
	Reset(ctx context.Context, force bool) error
	// PowerOn powers the machine on.
	PowerOn(ctx context.Context) error
	// PowerOff powers the machine off, gracefully if specified.
	PowerOff(ctx context.Context, graceful bool) error
	// PowerState returns the current power state.
	PowerState(ctx context.Context) (api.PowerState, error)

	// SetBoot records the boot configuration to apply at the next
	// PowerOn. It must NOT change power state.
	SetBoot(ctx context.Context, boot api.Boot) error
	// GetBoot returns the currently recorded boot override.
	GetBoot(ctx context.Context) (api.Boot, error)

	// InsertMedia attaches (or updates) a virtual media image. Like boot
	// overrides, changes take effect at the next PowerOn for launch-time
	// drivers.
	InsertMedia(ctx context.Context, m MediaSpec) error
	// EjectMedia detaches the virtual media device identified by deviceID.
	EjectMedia(ctx context.Context, deviceID string) error

	// ListMedia returns the current virtual media devices.
	ListMedia(ctx context.Context) ([]MediaState, error)
	// GetMedia gets the media specified by the given device id.
	GetMedia(ctx context.Context, deviceID string) (MediaState, error)

	// SerialLog returns the serial log of the machine.
	SerialLog(ctx context.Context) (string, error)

	// Close cleans up the machine and stops it if not stopped yet.
	// After calling close, a machine is unusable.
	Close() error
}
