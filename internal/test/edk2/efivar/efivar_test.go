// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package efivar

import (
	"bytes"
	"testing"
	"time"

	"github.com/ironcore-dev/metal-operator/internal/guid"
)

func TestEFITimeRoundTrip(t *testing.T) {
	ts := time.Date(2023, 3, 4, 5, 6, 7, 123456789, time.UTC)
	buf := AppendEFITime(nil, &ts)
	if len(buf) != EFITimeSize {
		t.Fatalf("AppendEFITime len = %d, want %d", len(buf), EFITimeSize)
	}
	got := ParseEFITime(buf)
	if got == nil {
		t.Fatal("ParseEFITime returned nil")
	}
	if !got.Equal(ts) || got.Location() != time.UTC {
		t.Errorf("ParseEFITime = %v, want %v", got, ts)
	}
}

func TestEFITimeZero(t *testing.T) {
	buf := AppendEFITime(nil, nil)
	if !bytes.Equal(buf, make([]byte, EFITimeSize)) {
		t.Errorf("AppendEFITime(nil) = %x, want zeros", buf)
	}
	if got := ParseEFITime(buf); got != nil {
		t.Errorf("ParseEFITime(zeros) = %v, want nil", got)
	}
	if got := ParseEFITime([]byte{1, 2, 3}); got != nil {
		t.Errorf("ParseEFITime(short) = %v, want nil", got)
	}
}

func TestCreateDefaults(t *testing.T) {
	l := List{}

	pk := l.Create("PK")
	wantAttr := AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess |
		AttrTimeBasedAuthenticatedWriteAccess
	if pk.Attr != wantAttr || pk.GUID != guid.EfiGlobalVariable {
		t.Errorf("PK defaults: attr=0x%x guid=%s, want attr=0x%x guid=%s",
			pk.Attr, pk.GUID, wantAttr, guid.EfiGlobalVariable)
	}

	db := l.Create("db")
	if db.GUID != guid.EfiImageSecurityDatabase {
		t.Errorf("db guid = %s, want %s", db.GUID, guid.EfiImageSecurityDatabase)
	}

	mok := l.Create("MokList")
	if mok.Attr != AttrNonVolatile|AttrBootserviceAccess || mok.GUID != guid.Shim {
		t.Errorf("MokList defaults: attr=0x%x guid=%s", mok.Attr, mok.GUID)
	}

	boot := l.Create("Boot0007")
	bootAttr := AttrNonVolatile | AttrBootserviceAccess | AttrRuntimeAccess
	if boot.Attr != bootAttr || boot.GUID != guid.EfiGlobalVariable {
		t.Errorf("Boot0007 defaults: attr=0x%x guid=%s", boot.Attr, boot.GUID)
	}

	custom := l.Create("MyOwnVariable")
	if custom.Attr != AttrDefault || custom.GUID != guid.EfiGlobalVariable {
		t.Errorf("custom defaults: attr=0x%x guid=%s", custom.Attr, custom.GUID)
	}
}

func TestListOps(t *testing.T) {
	l := List{}
	if v := l.SetBool("SecureBoot", true); !bytes.Equal(v.Data, []byte{1}) {
		t.Errorf("SetBool(true) data = %x", v.Data)
	}
	if v := l.SetUint32("ConInDev", 42); !bytes.Equal(v.Data, []byte{42, 0, 0, 0}) {
		t.Errorf("SetUint32 data = %x", v.Data)
	}
	l.SetData("BlobVar", []byte{1, 2, 3})

	names := l.Names()
	want := []string{"BlobVar", "ConInDev", "SecureBoot"}
	if len(names) != len(want) {
		t.Fatalf("Names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("Names = %v, want %v", names, want)
		}
	}

	if !l.Delete("SecureBoot") {
		t.Error("Delete(SecureBoot) = false, want true")
	}
	if l.Delete("SecureBoot") {
		t.Error("Delete(SecureBoot) again = true, want false")
	}
	if l.Get("SecureBoot") != nil {
		t.Error("Get(SecureBoot) after delete != nil")
	}
}

func TestUpdateTime(t *testing.T) {
	l := List{}

	// without the time-based auth attribute the timestamp stays nil
	plain := l.Create("SecureBootEnable")
	plain.SetBool(true)
	if plain.Time != nil {
		t.Errorf("plain var time = %v, want nil", plain.Time)
	}

	// with the attribute the timestamp is set and never moves backwards
	ts0 := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	auth := l.Create("db")
	auth.Time = &ts0
	auth.SetData([]byte{0x42})
	if auth.Time == nil || !auth.Time.Equal(ts0) {
		t.Errorf("auth var time = %v, want %v (not moved backwards)", auth.Time, ts0)
	}

	fresh := l.Create("KEK")
	fresh.SetData([]byte{0x42})
	if fresh.Time == nil {
		t.Error("fresh auth var time = nil, want set")
	}
}
