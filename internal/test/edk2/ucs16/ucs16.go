// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package ucs16

import (
	"encoding"
	"encoding/binary"
	"fmt"
	"unicode/utf16"
)

var (
	// Compile-time checks for the well-known encoding interfaces.
	_ encoding.BinaryMarshaler   = String("")
	_ encoding.BinaryUnmarshaler = (*String)(nil)
	_ fmt.Stringer               = String("")
)

// String is an EFI UCS-16 string. Internally it is held as a regular Go
// (UTF-8) string and transcoded to/from UCS-16 when (un)marshaled.
type String string

// FromString converts a Go string to a UCS-16 string.
func FromString(s string) String { return String(s) }

// String returns the UCS-16 string as a regular Go (UTF-8) string.
func (s String) String() string { return string(s) }

// MarshalBinary implements encoding.BinaryMarshaler. It returns the
// string encoded as UCS-16 (UTF-16LE) including the terminating NUL
// character.
func (s String) MarshalBinary() ([]byte, error) {
	u16 := utf16.Encode([]rune(s))
	// Allocate space for all uint16 code units plus 2 bytes for the NUL terminator.
	buf := make([]byte, (len(u16)+1)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	// The final 2 bytes are already 0x0000 from make().
	return buf, nil
}

// UnmarshalBinary implements encoding.BinaryUnmarshaler. It decodes
// UCS-16 (UTF-16LE) data, stopping at the terminating NUL character or
// at the end of data, whatever comes first.
func (s *String) UnmarshalBinary(data []byte) error {
	var u16 []uint16
	for i := 0; i+2 <= len(data); i += 2 {
		v := binary.LittleEndian.Uint16(data[i:])
		if v == 0 {
			break
		}
		u16 = append(u16, v)
	}
	*s = String(utf16.Decode(u16))
	return nil
}

// Size returns the number of bytes MarshalBinary produces, i.e. the
// UCS-16 encoding including the terminating NUL character.
func (s String) Size() int {
	return (len(utf16.Encode([]rune(s))) + 1) * 2
}
