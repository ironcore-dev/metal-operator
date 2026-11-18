// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

type Node interface {
	node()
}

type Cmdline interface {
	cmdline()
}

// PFlash is a pflash (parallel-flash / firmware) drive, attached via
// -drive if=pflash. It is the conventional way to attach a UEFI firmware
// image (edk2/OVMF code) or its writable variable store at launch time; it
// cannot be hotplugged.
type PFlash struct {
	// File is the path to the flash image on the host.
	File string

	// ReadOnly marks the drive read-only (convention: set for the code
	// image, unset for the per-VM variable store).
	ReadOnly bool

	// Format is the image format. For pflash this is always "raw".
	Format string
}

func (*PFlash) cmdline() {}

// NetUser describes a slirp user-mode network backend.
type NetUser struct {
	// DNS is the address of the built-in DNS server inside the slirp network,
	// e.g. "10.0.2.53". If empty, slirp's default is used.
	DNS string

	// Fwd are guest-to-host forwardings, e.g. "tcp:127.0.0.1:8053-10.0.2.15:53".
	Fwd []string
}

// NetStream describes a stream network backend connecting to a TCP server.
type NetStream struct {
	// Host is the host of the TCP server to connect to.
	Host string

	// Port is the port of the TCP server to connect to.
	Port string
}
