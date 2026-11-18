// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package ucs16

import (
	"bytes"
	"testing"
)

func TestMarshal(t *testing.T) {
	// "SecureBoot" in UTF-16LE with terminating NUL
	want := []byte{
		'S', 0, 'e', 0, 'c', 0, 'u', 0, 'r', 0, 'e', 0,
		'B', 0, 'o', 0, 'o', 0, 't', 0, 0, 0,
	}
	s := FromString("SecureBoot")
	got, err := s.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("MarshalBinary = %x, want %x", got, want)
	}
	if s.Size() != len(want) {
		t.Errorf("Size = %d, want %d", s.Size(), len(want))
	}
}

func TestRoundTrip(t *testing.T) {
	for _, s := range []string{"", "dbx", "Boot0001", "Ümläute", "🚀emoji"} {
		got, err := FromString(s).MarshalBinary()
		if err != nil {
			t.Fatalf("MarshalBinary(%q): %v", s, err)
		}
		var back String
		if err := back.UnmarshalBinary(got); err != nil {
			t.Fatalf("UnmarshalBinary(%q): %v", s, err)
		}
		if back.String() != s {
			t.Errorf("round trip = %q, want %q", back.String(), s)
		}
	}
}

func TestUnmarshalStopsAtNUL(t *testing.T) {
	in := []byte{'A', 0, 'B', 0, 0, 0, 'C', 0}
	var s String
	if err := s.UnmarshalBinary(in); err != nil {
		t.Fatalf("UnmarshalBinary: %v", err)
	}
	if s.String() != "AB" {
		t.Errorf("UnmarshalBinary = %q, want %q", s.String(), "AB")
	}
}

func TestUnmarshalUnterminatedAndOdd(t *testing.T) {
	// no terminator, trailing odd byte is dropped
	in := []byte{'O', 0, 'K', 0, 'X'}
	var s String
	if err := s.UnmarshalBinary(in); err != nil {
		t.Fatalf("UnmarshalBinary: %v", err)
	}
	if s.String() != "OK" {
		t.Errorf("UnmarshalBinary = %q, want %q", s.String(), "OK")
	}
}
