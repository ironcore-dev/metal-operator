// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package guid

import (
	"encoding/json"
	"testing"
)

func TestAuthVarsWireBytes(t *testing.T) {
	// aaf32c78-947b-439a-a180-2e144ec37792 in EFI mixed-endian layout
	want := []byte{0x78, 0x2c, 0xf3, 0xaa, 0x7b, 0x94, 0x9a, 0x43,
		0xa1, 0x80, 0x2e, 0x14, 0x4e, 0xc3, 0x77, 0x92}
	g, err := FromLE(want)
	if err != nil {
		t.Fatalf("FromLE: %v", err)
	}
	if g != AuthVars {
		t.Fatalf("FromLE = %s, want %s", g, AuthVars)
	}
	got, err := AuthVars.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("MarshalBinary = %x, want %x", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, s := range []string{
		"8be4df61-93ca-11d2-aa0d-00e098032b8c",
		"fff12b8d-7696-4c8b-a985-2747075b4f50",
		"00000000-0000-0000-0000-000000000000",
		"ffffffff-ffff-ffff-ffff-ffffffffffff",
	} {
		g, err := Parse(s)
		if err != nil {
			t.Fatalf("Parse(%q): %v", s, err)
		}
		if g.String() != s {
			t.Errorf("String = %q, want %q", g.String(), s)
		}
		bin, _ := g.MarshalBinary()
		var back GUID
		if err := back.UnmarshalBinary(bin); err != nil {
			t.Fatalf("UnmarshalBinary: %v", err)
		}
		if back != g {
			t.Errorf("binary round trip = %s, want %s", back, g)
		}
	}
}

func TestParseNames(t *testing.T) {
	for _, s := range []string{"AuthVars", "authvars", "guid:AuthVars"} {
		g, err := Parse(s)
		if err != nil {
			t.Fatalf("Parse(%q): %v", s, err)
		}
		if g != AuthVars {
			t.Errorf("Parse(%q) = %s, want %s", s, g, AuthVars)
		}
	}
	if _, err := Parse("nosuchguid"); err == nil {
		t.Error("Parse(nosuchguid) succeeded, want error")
	}
}

func TestName(t *testing.T) {
	if got := Name(AuthVars); got != "guid:AuthVars" {
		t.Errorf("Name(AuthVars) = %q", got)
	}
	unknown := MustParse("12345678-1234-1234-1234-123456789abc")
	if got := Name(unknown); got != "12345678-1234-1234-1234-123456789abc" {
		t.Errorf("Name(unknown) = %q", got)
	}
}

func TestUnmarshalShortBuffer(t *testing.T) {
	var g GUID
	if err := g.UnmarshalBinary([]byte{1, 2, 3}); err == nil {
		t.Error("UnmarshalBinary with short buffer succeeded, want error")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	// sanity check that the TextMarshaler/TextUnmarshaler interfaces
	// plug into other encoders as expected
	enc, err := json.Marshal(EfiGlobalVariable)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var g GUID
	if err := json.Unmarshal(enc, &g); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if g != EfiGlobalVariable {
		t.Errorf("json round trip = %s, want %s", g, EfiGlobalVariable)
	}
}
