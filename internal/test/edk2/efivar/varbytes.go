// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package efivar

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"github.com/ironcore-dev/metal-operator/internal/guid"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/ucs16"
)

const (
	// VarMagic is the 0x55aa start id of a variable record.
	VarMagic = 0x55aa

	// VarStateAdded marks a record whose variable is present (VAR_ADDED).
	// Any other state means the record is deleted or a leftover of an
	// interrupted update.
	VarStateAdded = 0x3f

	// VarHeaderSize is the on-disk size of the (authenticated) variable
	// record header up to and including the vendor GUID:
	// 2 (id) + 1 (state) + 1 (reserved) + 4 (attrs) + 8 (monotonic
	// count) + 16 (timestamp) + 4 (pubkey index) + 4 (name size) +
	// 4 (data size) + 16 (vendor GUID).
	VarHeaderSize = 60
)

// MarshalBinary serializes the variable into the on-disk record format
// of the (time-based authenticated) variable store, including 4 byte
// alignment padding. The state is always written as VAR_ADDED: a store
// only ever contains added variables.
func (v *Var) MarshalBinary() ([]byte, error) {
	name, err := v.Name.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("variable %q: %w", v.Name.String(), err)
	}
	vGuid, err := v.GUID.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("variable %q: %w", v.Name.String(), err)
	}

	size := (VarHeaderSize + len(name) + len(v.Data) + 3) &^ 3
	blob := make([]byte, size)
	// padding bytes (and unused header fields) are 0xff-filled below;
	// start from a clean 0xff buffer like erased flash.
	for i := range blob {
		blob[i] = 0xff
	}
	binary.LittleEndian.PutUint16(blob[0:], VarMagic)
	blob[2] = VarStateAdded
	blob[3] = 0 // reserved
	binary.LittleEndian.PutUint32(blob[4:], v.Attr)
	binary.LittleEndian.PutUint64(blob[8:], v.Count)
	copy(blob[16:], AppendEFITime(nil, v.Time))
	binary.LittleEndian.PutUint32(blob[32:], v.PKIdx)
	binary.LittleEndian.PutUint32(blob[36:], uint32(len(name)))
	binary.LittleEndian.PutUint32(blob[40:], uint32(len(v.Data)))
	copy(blob[44:], vGuid)
	copy(blob[VarHeaderSize:], name)
	copy(blob[VarHeaderSize+len(name):], v.Data)
	return blob, nil
}

// UnmarshalBytes decodes exactly one variable record — header, name
// and data, without the 4 byte alignment padding — into v. It fails
// unless the record is exactly as long as its header claims, so a
// mis-sliced or truncated record is rejected.
func (v *Var) UnmarshalBytes(rec []byte) error {
	if len(rec) < VarHeaderSize {
		return fmt.Errorf("record too short (%d bytes, header alone is %d)", len(rec), VarHeaderSize)
	}
	if magic := binary.LittleEndian.Uint16(rec); magic != VarMagic {
		return fmt.Errorf("not a variable record (bad start id 0x%04x)", magic)
	}
	nameSize := int(binary.LittleEndian.Uint32(rec[36:]))
	dataSize := int(binary.LittleEndian.Uint32(rec[40:]))
	size := VarHeaderSize + nameSize + dataSize
	if size < VarHeaderSize || size != len(rec) {
		return fmt.Errorf("record header claims %d bytes of name + data, buffer holds %d",
			nameSize+dataSize, len(rec)-VarHeaderSize)
	}
	var name ucs16.String
	if err := name.UnmarshalBinary(rec[VarHeaderSize : VarHeaderSize+nameSize]); err != nil {
		return err
	}
	g, err := guid.FromLE(rec[44:VarHeaderSize])
	if err != nil {
		return err
	}

	v.Name = name
	v.GUID = g
	v.Attr = binary.LittleEndian.Uint32(rec[4:])
	v.Count = binary.LittleEndian.Uint64(rec[8:])
	v.PKIdx = binary.LittleEndian.Uint32(rec[32:])
	v.Time = ParseEFITime(rec[16:32])
	v.Data = bytes.Clone(rec[VarHeaderSize+nameSize:])
	return nil
}
