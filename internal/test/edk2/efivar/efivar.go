// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

// Package efivar implements EFI variables: the (name, GUID, attributes,
// data) tuples stored in a variable store, the well-known default
// attributes and GUIDs of the usual secure-boot and shim variables, and
// (un)marshaling of the 16 byte EFI_TIME structure.
//
// The binary record encoding of a single variable lives on Var itself
// (varbytes.go, MarshalBytes/UnmarshalBytes); the whole-store framing
// (firmware volume and variable store headers, record framing, fault
// tolerant write layout) lives in the varstore package, mirroring the
// split between efivar.py and edk2.py in virt-firmware
// (https://gitlab.com/kraxel/virt-firmware).
package efivar

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ironcore-dev/metal-operator/internal/guid"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/ucs16"
)

// EFI variable attributes.
const (
	AttrNonVolatile                       uint32 = 0x00000001
	AttrBootserviceAccess                 uint32 = 0x00000002
	AttrRuntimeAccess                     uint32 = 0x00000004
	AttrHardwareErrorRecord               uint32 = 0x00000008
	AttrAuthenticatedWriteAccess          uint32 = 0x00000010 // deprecated
	AttrTimeBasedAuthenticatedWriteAccess uint32 = 0x00000020
	AttrAppendWrite                       uint32 = 0x00000040

	// AttrDefault is used when no well-known defaults apply.
	AttrDefault = AttrNonVolatile | AttrBootserviceAccess
)

// Var is a single EFI variable.
type Var struct {
	Name  ucs16.String // variable name
	GUID  guid.GUID    // vendor GUID
	Attr  uint32       // variable attributes (Attr* constants)
	Data  []byte       // variable data
	Count uint64       // MonotonicCount
	PKIdx uint32       // PubKeyIndex
	Time  *time.Time   // authentication timestamp, nil when not set
}

// Clone returns a deep copy of the variable. (Name is an immutable
// string type and GUID a value type, only Data and Time need copying.)
func (v *Var) Clone() *Var {
	c := *v
	c.Data = bytes.Clone(v.Data)
	if v.Time != nil {
		t := *v.Time
		c.Time = &t
	}
	return &c
}

// HasTimeBasedAuth reports whether the variable uses time-based
// authenticated write access (and therefore carries a timestamp).
func (v *Var) HasTimeBasedAuth() bool {
	return v.Attr&AttrTimeBasedAuthenticatedWriteAccess != 0
}

// UpdateTime bumps the authentication timestamp to the current time
// (UTC). It is a no-op for variables without time-based authenticated
// write access and never moves the timestamp backwards.
func (v *Var) UpdateTime() {
	if !v.HasTimeBasedAuth() {
		return
	}
	now := time.Now().UTC()
	if v.Time == nil || v.Time.Before(now) {
		v.Time = &now
	}
}

// SetData replaces the variable data and updates the timestamp.
func (v *Var) SetData(data []byte) {
	v.Data = data
	v.UpdateTime()
}

// SetBool sets the variable data to a boolean value (0x00 / 0x01) and
// updates the timestamp.
func (v *Var) SetBool(on bool) {
	if on {
		v.SetData([]byte{0x01})
	} else {
		v.SetData([]byte{0x00})
	}
}

// SetUint32 sets the variable data to a little-endian uint32 value and
// updates the timestamp.
func (v *Var) SetUint32(val uint32) {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, val)
	v.SetData(b)
}

type varDefaults struct {
	attr uint32
	guid guid.GUID
}

// Well-known attribute/GUID defaults (see virt.firmware.efi.efivar).
var defaults = map[string]varDefaults{
	"SecureBoot": {
		attr: AttrBootserviceAccess | AttrRuntimeAccess,
		guid: guid.EfiGlobalVariable,
	},
	"SecureBootEnable": {
		attr: AttrNonVolatile | AttrBootserviceAccess,
		guid: guid.EfiSecureBootEnableDisable,
	},
	"CustomMode": {
		attr: AttrNonVolatile | AttrBootserviceAccess,
		guid: guid.EfiCustomModeEnable,
	},
	"PK": {
		attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess |
			AttrTimeBasedAuthenticatedWriteAccess,
		guid: guid.EfiGlobalVariable,
	},
	"KEK": {
		attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess |
			AttrTimeBasedAuthenticatedWriteAccess,
		guid: guid.EfiGlobalVariable,
	},
	"db": {
		attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess |
			AttrTimeBasedAuthenticatedWriteAccess,
		guid: guid.EfiImageSecurityDatabase,
	},
	"dbx": {
		attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess |
			AttrTimeBasedAuthenticatedWriteAccess,
		guid: guid.EfiImageSecurityDatabase,
	},
	"MokList":          {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"MokListX":         {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"MokListTrusted":   {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"SbatLevel":        {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"SHIM_DEBUG":       {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"SHIM_VERBOSE":     {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"FALLBACK_VERBOSE": {attr: AttrNonVolatile | AttrBootserviceAccess, guid: guid.Shim},
	"FB_NO_REBOOT":     {attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess, guid: guid.Shim},
}

var bootDefaults = varDefaults{
	attr: AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess,
	guid: guid.EfiGlobalVariable,
}

// List is a collection of EFI variables keyed by (UTF-8) name.
type List map[string]*Var

func (l List) UnmarshalBinary(data []byte) error {
	for pos := 0; pos < len(data); {
		if pos+VarHeaderSize > len(data) {
			// Remaining space is smaller than a variable header:
			// only happens with the (0xff) padding tail, stop here.
			break
		}
		if binary.LittleEndian.Uint16(data[pos:]) != VarMagic {
			break
		}
		state := data[pos+2]
		nameSize := binary.LittleEndian.Uint32(data[pos+36:])
		dataSize := binary.LittleEndian.Uint32(data[pos+40:])
		next := pos + VarHeaderSize + int(nameSize) + int(dataSize)
		if next < pos || next > len(data) {
			return fmt.Errorf("variable at offset 0x%x extends past the end of the store", pos)
		}

		if state == VarStateAdded {
			v := &Var{}
			if err := v.UnmarshalBytes(data[pos:next]); err != nil {
				return fmt.Errorf("variable at offset 0x%x: %w", pos, err)
			}
			l[v.Name.String()] = v
		}

		// advance to the next, 4 byte aligned record
		pos = (next + 3) &^ 3
	}
	return nil
}

func (l List) MarshalBinary() ([]byte, error) {
	var blob []byte
	for _, name := range l.Names() {
		b, err := l[name].MarshalBinary()
		if err != nil {
			return nil, err
		}
		blob = append(blob, b...)
	}
	return blob, nil
}

// Clone returns a deep copy of the list: the variables themselves are
// cloned as well, so the result shares no memory with the original.
func (l List) Clone() List {
	c := make(List, len(l))
	for name, v := range l {
		c[name] = v.Clone()
	}
	return c
}

// Get returns the variable with the given name, or nil.
func (l List) Get(name string) *Var { return l[name] }

// Create creates a new variable with the given name, initializes
// attributes and GUID from the well-known defaults ("Boot*" names get
// the boot defaults), stores it in the list and returns it.
// An existing variable with the same name is replaced.
func (l List) Create(name string) *Var {
	v := &Var{
		Name: ucs16.FromString(name),
		GUID: guid.EfiGlobalVariable,
		Attr: AttrDefault,
	}
	if d, ok := defaults[name]; ok {
		v.Attr = d.attr
		v.GUID = d.guid
	} else if strings.HasPrefix(name, "Boot") {
		v.Attr = bootDefaults.attr
		v.GUID = bootDefaults.guid
	}
	l[name] = v
	return v
}

// Delete removes the variable with the given name and reports whether
// it existed.
func (l List) Delete(name string) bool {
	if _, ok := l[name]; !ok {
		return false
	}
	delete(l, name)
	return true
}

// Names returns the sorted variable names.
func (l List) Names() []string {
	names := make([]string, 0, len(l))
	for name := range l {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// SetBool sets (creating it if needed) the named variable to a boolean
// value and returns the variable.
func (l List) SetBool(name string, on bool) *Var {
	v := l.Get(name)
	if v == nil {
		v = l.Create(name)
	}
	v.SetBool(on)
	return v
}

// SetUint32 sets (creating it if needed) the named variable to an
// uint32 value and returns the variable.
func (l List) SetUint32(name string, val uint32) *Var {
	v := l.Get(name)
	if v == nil {
		v = l.Create(name)
	}
	v.SetUint32(val)
	return v
}

// SetData sets (creating it if needed) the named variable data and
// returns the variable.
func (l List) SetData(name string, data []byte) *Var {
	v := l.Get(name)
	if v == nil {
		v = l.Create(name)
	}
	v.SetData(data)
	return v
}

// EFITimeSize is the binary size of struct EFI_TIME.
const EFITimeSize = 16

// ParseEFITime decodes a struct EFI_TIME (16 bytes, first bytes of
// data). It returns nil when the Year field is zero, i.e. no timestamp
// is present. Following the UEFI runtime the TimeZone field is ignored
// and the time is returned in UTC.
func ParseEFITime(data []byte) *time.Time {
	if len(data) < EFITimeSize {
		return nil
	}
	year := int(binary.LittleEndian.Uint16(data[0:]))
	if year == 0 {
		return nil
	}
	t := time.Date(year,
		time.Month(data[2]), int(data[3]),
		int(data[4]), int(data[5]), int(data[6]),
		int(binary.LittleEndian.Uint32(data[8:])),
		time.UTC)
	return &t
}

// AppendEFITime appends the 16 byte struct EFI_TIME encoding of t to
// dst. A nil time is encoded as 16 zero bytes.
func AppendEFITime(dst []byte, t *time.Time) []byte {
	var buf [EFITimeSize]byte
	if t != nil {
		u := t.UTC()
		binary.LittleEndian.PutUint16(buf[0:], uint16(u.Year()))
		buf[2] = byte(u.Month())
		buf[3] = byte(u.Day())
		buf[4] = byte(u.Hour())
		buf[5] = byte(u.Minute())
		buf[6] = byte(u.Second())
		// buf[7]: Pad1, left zero
		binary.LittleEndian.PutUint32(buf[8:], uint32(u.Nanosecond()))
		// buf[10:16]: TimeZone, Daylight, Pad2, left zero (like the
		// reference implementation).
	}
	return append(dst, buf[:]...)
}
