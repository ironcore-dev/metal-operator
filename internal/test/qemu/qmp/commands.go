// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qmp

import "github.com/ironcore-dev/metal-operator/internal/test/qemu/node"

type BlockdevAdd struct {
	node.Blockdev
}

func (b *BlockdevAdd) Execute() string { return "blockdev-add" }
func (b *BlockdevAdd) Args() any       { return b.Blockdev }

type BlockdevDel struct {
	NodeName string `json:"node-name"`
}

func (b *BlockdevDel) Execute() string { return "blockdev-del" }

// BlockdevChangeMedium swaps the medium of a removable block backend
// (blockdev-change-medium). The device using the backend keeps running; the
// guest sees a newly inserted medium.
type BlockdevChangeMedium struct {
	// ID is the qdev ID of the device holding the medium (e.g. "cd0").
	ID string `json:"id"`

	// Filename is the path or URL of the new medium image.
	Filename string `json:"filename"`

	// Format is the image format of the medium (e.g. "raw").
	Format string `json:"format"`
}

func (*BlockdevChangeMedium) Execute() string { return "blockdev-change-medium" }

// BlockdevRemoveMedium detaches and deletes a removable block backend
// (blockdev-remove-medium), leaving the device without media.
type BlockdevRemoveMedium struct {
	// ID is the qdev ID of the device holding the medium (e.g. "cd0").
	ID string `json:"id"`
}

func (*BlockdevRemoveMedium) Execute() string { return "blockdev-remove-medium" }

// BlockdevOpenTray opens the tray of a removable-media device (blockdev-open-tray); required before
// blockdev-remove-medium.
type BlockdevOpenTray struct {
	// ID is the qdev ID of the device (e.g. "cd0").
	ID string `json:"id"`
	// Force opens the tray even if the guest has locked it.
	Force bool `json:"force,omitempty"`
}

func (*BlockdevOpenTray) Execute() string { return "blockdev-open-tray" }

type DeviceDel struct {
	ID string `json:"id"`
}

func (*DeviceDel) Execute() string { return "device_del" }

// Continue resumes a frozen VM (qmp "cont").
type Continue struct{}

func (*Continue) Execute() string { return "cont" }

type DeviceAdd struct {
	node.Device
}

func (d *DeviceAdd) Execute() string { return "device_add" }
func (d *DeviceAdd) Args() any       { return d.Device }

// NetdevType is the type of a netdev_add backend.
type NetdevType string

const (
	// NetdevTypeUser is a slirp user-mode network backend.
	NetdevTypeUser NetdevType = "user"

	// NetdevTypeStream is a stream network backend connecting to a TCP
	// server.
	NetdevTypeStream NetdevType = "stream"
)

// NetdevAdd is the netdev_add command, creating a network backend. The
// contents of User resp. Stream are only used if Type matches.
type NetdevAdd struct {
	Netdev node.Netdev
}

func (*NetdevAdd) Execute() string { return "netdev-add" }
func (n *NetdevAdd) Args() any     { return n.Netdev }

type ObjectAdd struct {
	ID   string
	File string
}

type SystemPowerdown struct{}

func (*SystemPowerdown) Execute() string { return "system_powerdown" }

type SystemReset struct{}

func (*SystemReset) Execute() string { return "system_reset" }

type Quit struct{}

func (*Quit) Execute() string { return "quit" }

type QueryStatus struct{}

func (*QueryStatus) Execute() string { return "query-status" }

type RunState string

const (
	RunStateRunning   RunState = "running"
	RunStateShutdown  RunState = "shutdown"
	RunStatePrelaunch RunState = "prelaunch"
)

type StatusInfo struct {
	Running bool     `json:"running"`
	Status  RunState `json:"status"`
}
