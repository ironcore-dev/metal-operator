// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

// Package varstore reads and writes edk2 EFI variable store (firmware
// volume) images, both in raw format (e.g. OVMF_VARS.fd) and qcow2
// format (with the help of qemu-img).
//
// It is a Go port of virt/firmware/varstore/edk2.py from the
// virt-firmware project (https://gitlab.com/kraxel/virt-firmware),
// with Go-style error handling instead of logging/sys.exit().
package varstore

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/ironcore-dev/metal-operator/internal/guid"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/efivar"
)

const (
	// fvSignature is the '_FVH' signature of a PI firmware volume header,
	// as a little-endian uint32.
	fvSignature = 0x4856465f

	// Variable store header fields.
	varStoreFormatted = 0x5a // VARIABLE_STORE_FORMATTED
	varStoreHealthy   = 0xfe // VARIABLE_STORE_HEALTHY

	// varStoreHeaderSize is the on-disk size of the (authenticated)
	// variable store header: 16 (GUID) + 4 (size) + 1 (format) +
	// 1 (state) + 6 (reserved).
	varStoreHeaderSize = 28
)

// Edk2VarStore is an edk2 EFI variable store backed by a raw image.
// The store is parsed eagerly: the variables are kept decoded and the
// parts of the image outside the variable area are kept verbatim, so
// the complete image can be rebuilt without holding on to the raw
// image.
type Edk2VarStore struct {
	filename string
	prefix   []byte      // image before the variable area: any leading data, firmware volume header, variable store header
	suffix   []byte      // image after the variable area: FTW blocks, padding
	vars     efivar.List // parsed variables
	capacity int         // size of the variable area in bytes
}

// Filename returns the name of the file the store was read from
// (empty when parsed from memory).
func (s *Edk2VarStore) Filename() string { return s.filename }

// Capacity returns the number of bytes available for variables in the
// store.
func (s *Edk2VarStore) Capacity() int { return s.capacity }

// FindNvData scans data for a firmware volume carrying the edk2 NV data
// (variable store) GUID and returns its offset, or -1 when not found.
// Slices of the image tagged with the FFS GUID are skipped using their
// length field; anything else advances the scan by 1024 bytes.
func FindNvData(data []byte) int {
	for offset := 0; offset+64 < len(data); {
		g, err := guid.FromLE(data[offset+16 : offset+32])
		if err == nil {
			switch g {
			case guid.NvData:
				return offset
			case guid.Ffs:
				length := binary.LittleEndian.Uint64(data[offset+32 : offset+40])
				if length > 0 && length <= uint64(len(data)) {
					offset += int(length)
				} else {
					// avoid getting stuck on a bogus length
					offset += 1024
				}
				continue
			}
		}
		offset += 1024
	}
	return -1
}

// ProbeFile reports whether the given file looks like a raw edk2
// variable store, i.e. contains an NV data firmware volume.
func ProbeFile(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return FindNvData(data) >= 0, nil
}

// ParseFile reads and parses a raw edk2 variable store image.
func ParseFile(path string) (*Edk2VarStore, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.filename = path
	return s, nil
}

func (s *Edk2VarStore) UnmarshalBinary(data []byte) error {
	start, err := parseVolume(data)
	if err != nil {
		return err
	}

	varStart, varEnd, err := parseVarstore(data, start)
	if err != nil {
		return err
	}

	vl := make(efivar.List)
	if err := vl.UnmarshalBinary(data[varStart:varEnd]); err != nil {
		return err
	}

	*s = Edk2VarStore{
		// prefix/suffix are cloned so the backing array of data
		// (holding the whole variable area as well) can be freed.
		prefix:   bytes.Clone(data[:varStart]),
		suffix:   bytes.Clone(data[varEnd:]),
		vars:     vl,
		capacity: varEnd - varStart,
	}
	return nil
}

// Parse parses a raw edk2 variable store image held in memory.
func Parse(data []byte) (*Edk2VarStore, error) {
	s := &Edk2VarStore{}
	if err := s.UnmarshalBinary(data); err != nil {
		return nil, err
	}
	return s, nil
}

// parseVolume locates the NV data firmware volume, validates its header
// and returns the offset of the variable store header.
func parseVolume(data []byte) (int, error) {
	offset := FindNvData(data)
	if offset < 0 {
		return 0, errors.New("varstore not found (no NvData firmware volume)")
	}
	if offset+64 > len(data) {
		return 0, errors.New("firmware volume header is truncated")
	}
	sig := binary.LittleEndian.Uint32(data[offset+40:])
	if sig != fvSignature {
		return 0, fmt.Errorf("not a firmware volume (bad signature 0x%08x)", sig)
	}
	headerLen := int(binary.LittleEndian.Uint16(data[offset+48:]))
	return offset + headerLen, nil
}

// parseVarstore validates the variable store header at start and
// returns the byte range holding the variables. Errors carry the
// offset of the first variable relative to the containing image.
func parseVarstore(data []byte, start int) (int, int, error) {
	if start < 0 || start+22 > len(data) {
		return 0, 0, errors.New("variable store header is truncated")
	}
	g, err := guid.FromLE(data[start:])
	if err != nil {
		return 0, 0, err
	}
	size := binary.LittleEndian.Uint32(data[start+16:])
	format := data[start+20]
	state := data[start+21]
	if g != guid.AuthVars {
		return 0, 0, fmt.Errorf("unknown varstore guid: %s", guid.Name(g))
	}
	if format != varStoreFormatted {
		return 0, 0, fmt.Errorf("unknown varstore format: 0x%02x", format)
	}
	if state != varStoreHealthy {
		return 0, 0, fmt.Errorf("unknown varstore state: 0x%02x", state)
	}
	end := start + int(size)
	if end < start || end > len(data) {
		return 0, 0, fmt.Errorf("variable store size 0x%x exceeds image", size)
	}
	return start + varStoreHeaderSize, end, nil
}

// VarList returns a copy of the variables contained in the store.
func (s *Edk2VarStore) VarList() efivar.List {
	return s.vars.Clone()
}

func (s *Edk2VarStore) SetVarList(l efivar.List) {
	s.vars = l.Clone()
}

func (s *Edk2VarStore) MarshalBinary() ([]byte, error) {
	varsData, err := s.vars.MarshalBinary()
	if err != nil {
		return nil, err
	}

	if len(varsData) > s.capacity {
		return nil, fmt.Errorf("varstore is too small (%d > %d bytes)", len(varsData), s.capacity)
	}

	out := make([]byte, 0, len(s.prefix)+s.capacity+len(s.suffix))
	out = append(out, s.prefix...)
	out = append(out, varsData...)
	for i := len(varsData); i < s.capacity; i++ {
		out = append(out, 0xff)
	}
	out = append(out, s.suffix...)
	return out, nil
}

func Write(s *Edk2VarStore) ([]byte, error) {
	return s.MarshalBinary()
}

func WriteFile(filename string, s *Edk2VarStore) error {
	data, err := Write(s)
	if err != nil {
		return err
	}

	return os.WriteFile(filename, data, 0o644)
}
