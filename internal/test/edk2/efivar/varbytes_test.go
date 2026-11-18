// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package efivar_test

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/ironcore-dev/metal-operator/internal/guid"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/efivar"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/ucs16"
)

func TestMarshalBytesLayout(t *testing.T) {
	ts := time.Date(2024, 6, 7, 8, 9, 10, 0, time.UTC)
	v := &efivar.Var{
		Name: ucs16.FromString("db"),
		GUID: guid.EfiImageSecurityDatabase,
		Attr: efivar.AttrNonVolatile | efivar.AttrBootserviceAccess | efivar.AttrRuntimeAccess |
			efivar.AttrTimeBasedAuthenticatedWriteAccess,
		Data:  []byte{1, 2, 3},
		Count: 42,
		PKIdx: 1,
		Time:  &ts,
	}

	blob, err := v.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBytes: %v", err)
	}
	// 60 bytes header + 6 bytes name ("db\0" in UTF-16LE) + 3 bytes data
	// = 69, aligned to 72.
	if len(blob) != 72 {
		t.Fatalf("len(blob) = %d, want 72", len(blob))
	}
	if got := binary.LittleEndian.Uint16(blob[0:]); got != 0x55aa {
		t.Errorf("magic = 0x%x, want 0x55aa", got)
	}
	if blob[2] != 0x3f || blob[3] != 0 {
		t.Errorf("state/reserved = %02x %02x", blob[2], blob[3])
	}
	if got := binary.LittleEndian.Uint32(blob[4:]); got != v.Attr {
		t.Errorf("attr = 0x%x, want 0x%x", got, v.Attr)
	}
	if got := binary.LittleEndian.Uint64(blob[8:]); got != 42 {
		t.Errorf("count = %d, want 42", got)
	}
	if ts2 := efivar.ParseEFITime(blob[16:32]); ts2 == nil || !ts2.Equal(ts) {
		t.Errorf("timestamp = %v, want %v", ts2, ts)
	}
	if got := binary.LittleEndian.Uint32(blob[32:]); got != 1 {
		t.Errorf("pkidx = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint32(blob[36:]); got != 6 {
		t.Errorf("name size = %d, want 6", got)
	}
	if got := binary.LittleEndian.Uint32(blob[40:]); got != 3 {
		t.Errorf("data size = %d, want 3", got)
	}
	g, err := guid.FromLE(blob[44:60])
	if err != nil || g != guid.EfiImageSecurityDatabase {
		t.Errorf("vendor guid = %v, %v", g, err)
	}
	if !bytes.Equal(blob[60:66], []byte{'d', 0, 'b', 0, 0, 0}) {
		t.Errorf("name bytes = %x", blob[60:66])
	}
	if !bytes.Equal(blob[66:69], []byte{1, 2, 3}) {
		t.Errorf("data bytes = %x", blob[66:69])
	}
	if !bytes.Equal(blob[69:72], []byte{0xff, 0xff, 0xff}) {
		t.Errorf("padding = %x, want ff ff ff", blob[69:72])
	}
}

// marshalRecord returns the marshaled record of v without the 4 byte
// alignment padding, as UnmarshalBytes expects it.
func marshalRecord(t *testing.T, v *efivar.Var) []byte {
	t.Helper()
	blob, err := v.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBytes: %v", err)
	}
	name, err := v.Name.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal name: %v", err)
	}
	return blob[:efivar.VarHeaderSize+len(name)+len(v.Data)]
}

func TestVarBytesRoundTrip(t *testing.T) {
	ts := time.Date(2024, 6, 7, 8, 9, 10, 0, time.UTC)

	t.Run("authenticated", func(t *testing.T) {
		in := &efivar.Var{
			Name:  ucs16.FromString("PK"),
			GUID:  guid.EfiGlobalVariable,
			Attr:  efivar.AttrNonVolatile | efivar.AttrBootserviceAccess | efivar.AttrTimeBasedAuthenticatedWriteAccess,
			Data:  []byte{0xde, 0xad, 0xbe, 0xef},
			Count: 7,
			PKIdx: 3,
			Time:  &ts,
		}
		var out efivar.Var
		if err := out.UnmarshalBytes(marshalRecord(t, in)); err != nil {
			t.Fatalf("UnmarshalBytes: %v", err)
		}
		if out.Name != in.Name || out.GUID != in.GUID || out.Attr != in.Attr ||
			out.Count != in.Count || out.PKIdx != in.PKIdx {
			t.Errorf("round trip mismatch: %+v, want %+v", out, in)
		}
		if !bytes.Equal(out.Data, in.Data) {
			t.Errorf("data = %x, want %x", out.Data, in.Data)
		}
		if out.Time == nil || !out.Time.Equal(ts) {
			t.Errorf("time = %v, want %v", out.Time, ts)
		}
	})

	t.Run("plain", func(t *testing.T) {
		in := &efivar.Var{
			Name: ucs16.FromString("SecureBoot"),
			GUID: guid.EfiGlobalVariable,
			Attr: efivar.AttrBootserviceAccess | efivar.AttrRuntimeAccess,
			Data: []byte{0x01},
		}
		var out efivar.Var
		if err := out.UnmarshalBytes(marshalRecord(t, in)); err != nil {
			t.Fatalf("UnmarshalBytes: %v", err)
		}
		if out.Name != in.Name || !bytes.Equal(out.Data, in.Data) {
			t.Errorf("round trip mismatch: %+v, want %+v", out, in)
		}
		if out.Time != nil || out.Count != 0 || out.PKIdx != 0 {
			t.Errorf("time=%v count=%d pkidx=%d, want all unset", out.Time, out.Count, out.PKIdx)
		}
	})
}

func TestUnmarshalBytesErrors(t *testing.T) {
	good := marshalRecord(t, &efivar.Var{
		Name: ucs16.FromString("db"),
		GUID: guid.EfiGlobalVariable,
		Attr: efivar.AttrDefault,
		Data: []byte{1, 2, 3},
	})

	tests := []struct {
		name string
		rec  []byte
		want string
	}{
		{"too short", good[:efivar.VarHeaderSize-1], "record too short"},
		{"trailing padding", append(bytes.Clone(good), 0xff, 0xff, 0xff), "header claims"},
		{"truncated", good[:len(good)-2], "header claims"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var v efivar.Var
			if err := v.UnmarshalBytes(tc.rec); err == nil ||
				!strings.Contains(err.Error(), tc.want) {
				t.Errorf("UnmarshalBytes error = %v, want substring %q", err, tc.want)
			}
		})
	}

	t.Run("bad magic", func(t *testing.T) {
		rec := bytes.Clone(good)
		rec[0] = 0
		rec[1] = 0
		var v efivar.Var
		if err := v.UnmarshalBytes(rec); err == nil ||
			!strings.Contains(err.Error(), "not a variable record") {
			t.Errorf("UnmarshalBytes error = %v, want 'not a variable record'", err)
		}
	})
}
