// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

type Device interface {
	DriverName() string
	GetDriver() string
	GetID() string
	GetBus() string
	SetDriver(driver string)
	SetID(id string)
	SetBus(bus string)
}

type DeviceBase struct {
	// Driver is the driver of the device.
	Driver string `json:"driver"`
	// Bus is the bus to plug the device into.
	Bus string `json:"bus,omitempty"`
	// ID is the unique device id within the QEMU instance.
	ID string `json:"id"`
}

func (d *DeviceBase) cmdline()                {}
func (d *DeviceBase) GetDriver() string       { return d.Driver }
func (d *DeviceBase) GetBus() string          { return d.Bus }
func (d *DeviceBase) GetID() string           { return d.ID }
func (d *DeviceBase) SetDriver(driver string) { d.Driver = driver }
func (d *DeviceBase) SetID(id string)         { d.ID = id }
func (d *DeviceBase) SetBus(bus string)       { d.Bus = bus }

// Bridge is a pcie-pci-bridge. It can only be created at launch time (via
// Config.Devices: QEMU cannot hotplug a bridge onto the root bus) and
// provides a bus that accepts hotplugged PCI devices.
type Bridge struct {
	DeviceBase

	// Addr is the PCI slot address on the root bus, e.g. "0x2". Optional; if
	// empty, QEMU auto-assigns it.
	Addr string `json:"addr,omitempty"`
}

const DriverBridge = "pcie-pci-bridge"

func (*Bridge) DriverName() string { return DriverBridge }

// USBStorage is a usb-storage mass storage device (driver usb-storage)
// backed by a file on the host. It plugs into a USB port of an XHCI
// controller.
type USBStorage struct {
	DeviceBase

	Drive string `json:"drive"`
}

const DriverUSBStorage = "usb-storage"

func (*USBStorage) DriverName() string { return DriverUSBStorage }

// VirtIOBlk is a virtio block device PCI drive (driver virtio-blk-pci)
// backed by a file on the host.
type VirtIOBlk struct {
	DeviceBase

	Drive string `json:"drive"`
}

const DriverVirtIOBlk = "virtio-blk-pci"

func (*VirtIOBlk) DriverName() string { return DriverVirtIOBlk }

// VirtIORNG is a virtio random number generator PCI device
// (driver virtio-rng-pci).
type VirtIORNG struct {
	DeviceBase

	// File is the path to the entropy source on the host (e.g. /dev/urandom).
	// If empty, the builtin random backend is used.
	File string `json:"file,omitempty"`

	// Addr is the PCI slot address on the bus, e.g. "0x1". Optional; if empty,
	// QEMU auto-assigns it.
	Addr string `json:"addr,omitempty"`
}

const DriverVirtIORNG = "virtio-rng-pci"

func (*VirtIORNG) DriverName() string { return DriverVirtIORNG }

// VirtIOSCSIPCI is a virtio-scsi-pci SCSI host controller PCI device. It provides
// a SCSI bus (conventional name "<ID>.0") that scsi-cd devices plug
// into.
type VirtIOSCSIPCI struct {
	DeviceBase

	// Addr is the PCI slot address on the bus, e.g. "0x1". Optional; if empty,
	// QEMU auto-assigns it.
	Addr string `json:"addr,omitempty"`
}

const DriverSCSIPCI = "virtio-scsi-pci"

// SCSICD is a SCSI CD-ROM device (driver scsi-cd) plugging into a SCSI bus (e.g. of a VirtIOSCSIPCI).
// Unlike VirtIOBlk it has a removable medium, so media can be inserted / ejected at runtime.
type SCSICD struct {
	DeviceBase

	// Drive is the blockdev node name of the inserted medium. Empty means an empty tray.
	Drive string `json:"drive,omitempty"`
}

const DriverSCSICD = "scsi-cd"

func (*SCSICD) DriverName() string { return DriverSCSICD }

func (*VirtIOSCSIPCI) DriverName() string { return DriverSCSIPCI }

// XHCI is a qemu-xhci USB 3.0 host controller PCI device (driver qemu-xhci).
// It provides the USB buses usb-storage devices plug into.
type XHCI struct {
	DeviceBase

	// Addr is the PCI slot address on the bus, e.g. "0x1". Optional; if empty,
	// QEMU auto-assigns it.
	Addr string `json:"addr,omitempty"`
}

const DriverXHCI = "qemu-xhci"

func (*XHCI) DriverName() string { return DriverXHCI }

// VirtIONet is a virtio network PCI device (driver virtio-net-pci).
type VirtIONet struct {
	DeviceBase

	Netdev string `json:"netdev"`

	MAC string `json:"mac,omitempty"`
}

const DriverVirtIONet = "virtio-net-pci"

func (*VirtIONet) DriverName() string { return DriverVirtIONet }
