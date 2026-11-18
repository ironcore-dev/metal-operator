// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qemu

// This file renders a hypervisor.BootOverride into EFI variables inside the
// per-VM OVMF varstore. It mirrors (byte-compatible) what the day-1
// `virt-fw-vars --set-boot-uri` shell-out writes: an EFI_LOAD_OPTION with a
// Messaging/URI device path under a fixed Boot#### index, selected one-shot
// via BootNext or persistently via BootOrder.

import (
	"encoding/binary"
	"fmt"
	"net"
	"path"
	"strings"

	"github.com/ironcore-dev/metal-operator/internal/test/edk2/efivar"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/ucs16"
	"github.com/ironcore-dev/metal-operator/internal/test/hostalias"
	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

// bootHTTPIndex is the fixed boot option index used for the injected UEFI
// HTTP boot entry (same convention as virt-fw-vars --set-boot-uri).
const bootHTTPIndex uint16 = 0x0099

// bootPXEIndex is the fixed boot option index used for the injected UEFI
// network (PXE) boot entry.
const bootPXEIndex uint16 = 0x009a

// loadOptionActive marks an EFI_LOAD_OPTION as active.
const loadOptionActive uint32 = 0x00000001

// Device path node types used here (UEFI spec, section "Device Path").
const (
	dpTypeMessaging   = 0x03
	dpSubTypeMAC      = 0x0b
	dpSubTypeURI      = 0x18
	dpTypeEnd         = 0x7f
	dpSubTypeEndWhole = 0xff
)

func bootIndexName(idx uint16) string {
	return fmt.Sprintf("Boot%04X", idx)
}

// uriDevicePath builds a Messaging/URI device path node whose payload is the
// ASCII URI (without NUL), followed by the end-of-path node.
func uriDevicePath(uri string) []byte {
	u := []byte(uri)
	p := []byte{dpTypeMessaging, dpSubTypeURI, byte(4 + len(u)), byte((4 + len(u)) >> 8)}
	p = append(p, u...)
	return append(p, dpTypeEnd, dpSubTypeEndWhole, 0x04, 0x00)
}

// httpBootOption builds an EFI_LOAD_OPTION body:
// attributes u32 | FilePathListLength u16 | UCS-16 title (NUL terminated) |
// device path.
func httpBootOption(title, uri string) ([]byte, error) {
	desc, err := ucs16.FromString(title).MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("encode boot option title: %w", err)
	}
	devPath := uriDevicePath(uri)
	b := binary.LittleEndian.AppendUint32(nil, loadOptionActive)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(devPath)))
	b = append(b, desc...)
	return append(b, devPath...), nil
}

// removeIndex returns the boot order list (little-endian uint16s) with all
// occurrences of idx removed.
func removeIndex(data []byte, idx uint16) []byte {
	out := make([]byte, 0, len(data))
	for len(data) >= 2 {
		if v := binary.LittleEndian.Uint16(data); v != idx {
			out = binary.LittleEndian.AppendUint16(out, v)
		}
		data = data[2:]
	}
	return out
}

// prependIndex returns the boot order list with idx first (deduplicated).
func prependIndex(data []byte, idx uint16) []byte {
	return append(binary.LittleEndian.AppendUint16(nil, idx), removeIndex(data, idx)...)
}

// macDevicePath builds a Messaging/MAC-address device path node for the given
// MAC, followed by the end-of-path node. EDK2 boots a load option whose
// device path starts with a MAC node by PXE-booting the NIC with that
// hardware address.
func macDevicePath(mac net.HardwareAddr) []byte {
	// MAC device path node: 32-byte MAC field (6 bytes address, rest zero),
	// ifType 0x01 (ethernet). Node length is 4 + 32 + 1 = 37 (0x25).
	p := []byte{dpTypeMessaging, dpSubTypeMAC, 0x25, 0x00}
	p = append(p, mac[:]...)
	p = append(p, make([]byte, 26)...)
	p = append(p, 0x01)
	return append(p, dpTypeEnd, dpSubTypeEndWhole, 0x04, 0x00)
}

// pxeBootOption builds an EFI_LOAD_OPTION body for network (PXE) boot:
// attributes u32 | FilePathListLength u16 | UCS-16 title (NUL terminated) |
// MAC device path.
func pxeBootOption(title string, mac net.HardwareAddr) ([]byte, error) {
	desc, err := ucs16.FromString(title).MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("encode boot option title: %w", err)
	}
	devPath := macDevicePath(mac)
	b := binary.LittleEndian.AppendUint32(nil, loadOptionActive)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(devPath)))
	b = append(b, desc...)
	return append(b, devPath...), nil
}

func setBootEntry(vars efivar.List, idx uint16, entry []byte, continuous bool) {
	vars.SetData(bootIndexName(idx), entry)

	if continuous {
		order := vars.Get("BootOrder")
		if order == nil {
			order = vars.Create("BootOrder")
		}
		order.SetData(prependIndex(order.Data, idx))
	} else {
		vars.SetData("BootNext", binary.LittleEndian.AppendUint16(nil, idx))
	}
}

func applyPXEBootVars(vars efivar.List, mac net.HardwareAddr, continuous bool) error {
	deleteBootVars(vars)

	entry, err := pxeBootOption("pxe boot", mac)
	if err != nil {
		return err
	}

	setBootEntry(vars, bootPXEIndex, entry, continuous)
	return nil
}

func applyHTTPBootVars(vars efivar.List, guestURI string, continuous bool) error {
	deleteBootVars(vars)

	title := "netboot " + path.Base(strings.TrimRight(guestURI, "/"))
	entry, err := httpBootOption(title, guestURI)
	if err != nil {
		return err
	}

	setBootEntry(vars, bootHTTPIndex, entry, continuous)
	return nil
}

func deleteBootVars(vars efivar.List) {
	vars.Delete("BootNext")
	vars.Delete(bootIndexName(bootHTTPIndex))
	vars.Delete(bootIndexName(bootPXEIndex))
	if order := vars.Get("BootOrder"); order != nil {
		orderData := removeIndex(order.Data, bootHTTPIndex)
		orderData = removeIndex(orderData, bootPXEIndex)
		order.SetData(orderData)
	}
}

func applyBootOverride(vars efivar.List, boot api.Boot, hostAlias string, nicMAC net.HardwareAddr) error {
	if boot.OverrideEnabled == api.BootOverrideDisabled {
		return nil
	}

	switch boot.OverrideTarget {
	case api.UefiHTTPBootSource:
		guestURI, err := hostalias.AliasLocalhost(boot.HTTPBootURI, hostAlias)
		if err != nil {
			return err
		}
		return applyHTTPBootVars(vars, guestURI, boot.OverrideEnabled == api.ContinuousBootSourceOverrideEnabled)
	case api.PxeBootSource:
		return applyPXEBootVars(vars, nicMAC, boot.OverrideEnabled == api.ContinuousBootSourceOverrideEnabled)
	case api.NoneBootSource, api.CdBootSource, api.HddBootSource, api.UefiShellBootSource:
		// UefiShell is used as a neutral "parked" target; the firmware default boot order is good enough here.
		deleteBootVars(vars)
		return nil
	default:
		return fmt.Errorf("unsupported boot override mode %q", boot.OverrideTarget)
	}
}
