// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package varstore_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ironcore-dev/metal-operator/internal/guid"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/efivar"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/ucs16"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/varstore"
)

// ---------------------------------------------------------------------------
// test fixtures: build synthetic raw edk2 varstore images

const (
	testFVHeaderLen = 0x48
	testStoreHdrLen = 28
	fvSignatureLE   = 0x4856465f // "_FVH"
)

func mkVar(t *testing.T, name string, g guid.GUID, attr uint32, data []byte) *efivar.Var {
	t.Helper()
	return &efivar.Var{
		Name: ucs16.FromString(name),
		GUID: g,
		Attr: attr,
		Data: data,
	}
}

func marshalAll(t *testing.T, vars ...*efivar.Var) []byte {
	t.Helper()
	var blob []byte
	for _, v := range vars {
		b, err := v.MarshalBinary()
		if err != nil {
			t.Fatalf("MarshalVar(%q): %v", v.Name, err)
		}
		blob = append(blob, b...)
	}
	return blob
}

// buildImage assembles a raw edk2 varstore image (firmware volume header +
// variable store header + variables + 0xff slack) around varBlob.
func buildImage(t *testing.T, varBlob []byte, slack int) []byte {
	t.Helper()
	storeSize := testStoreHdrLen + len(varBlob) + slack
	fvLen := testFVHeaderLen + storeSize
	img := make([]byte, fvLen)
	for i := range img {
		img[i] = 0xff // erased flash
	}

	// firmware volume header
	for i := range 16 {
		img[i] = 0 // zero vector
	}
	copy(img[16:], guid.NvData.Bytes())
	binary.LittleEndian.PutUint64(img[32:], uint64(fvLen))
	binary.LittleEndian.PutUint32(img[40:], fvSignatureLE)
	binary.LittleEndian.PutUint32(img[44:], 0) // attributes
	binary.LittleEndian.PutUint16(img[48:], testFVHeaderLen)
	// checksum + ext header offset left 0
	img[55] = 2                                            // revision
	binary.LittleEndian.PutUint32(img[56:], 1)             // num blocks
	binary.LittleEndian.PutUint32(img[60:], uint32(fvLen)) // block size
	for i := 64; i < testFVHeaderLen; i++ {                // block map terminator
		img[i] = 0
	}

	// variable store header
	vs := testFVHeaderLen
	copy(img[vs:], guid.AuthVars.Bytes())
	binary.LittleEndian.PutUint32(img[vs+16:], uint32(storeSize))
	img[vs+20] = 0x5a // VARIABLE_STORE_FORMATTED
	img[vs+21] = 0xfe // VARIABLE_STORE_HEALTHY
	for i := vs + 22; i < vs+testStoreHdrLen; i++ {
		img[i] = 0
	}

	// variables; everything after varBlob stays 0xff
	copy(img[vs+testStoreHdrLen:], varBlob)
	return img
}

// threeVars returns a var blob with a bool var, a boot-order var and a
// time-stamped (authenticated) var.
func threeVars(t *testing.T) []byte {
	ts := time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)
	plain := mkVar(t, "SecureBoot", guid.EfiGlobalVariable,
		efivar.AttrBootserviceAccess|efivar.AttrRuntimeAccess,
		[]byte{0x01})
	order := mkVar(t, "BootOrder", guid.EfiGlobalVariable,
		efivar.AttrNonVolatile|efivar.AttrBootserviceAccess|efivar.AttrRuntimeAccess,
		[]byte{0x01, 0x00, 0x00, 0x00, 0x05, 0x00})
	order.Count = 3
	pk := mkVar(t, "PK", guid.EfiGlobalVariable,
		efivar.AttrNonVolatile|efivar.AttrBootserviceAccess|efivar.AttrRuntimeAccess|
			efivar.AttrTimeBasedAuthenticatedWriteAccess,
		[]byte{0xde, 0xad, 0xbe, 0xef})
	pk.PKIdx = 7
	pk.Time = &ts
	return marshalAll(t, plain, order, pk)
}

// ---------------------------------------------------------------------------

func TestParseAndVarList(t *testing.T) {
	img := buildImage(t, threeVars(t), 512)

	s, err := varstore.Parse(img)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := s.Capacity(), 512+len(threeVars(t)); got != want {
		t.Errorf("Capacity = %d, want %d", got, want)
	}

	list := s.VarList()
	want := []string{"BootOrder", "PK", "SecureBoot"}
	names := list.Names()
	if len(names) != len(want) {
		t.Fatalf("Names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("Names = %v, want %v", names, want)
		}
	}

	sb := list.Get("SecureBoot")
	if !bytes.Equal(sb.Data, []byte{0x01}) {
		t.Errorf("SecureBoot data = %x, want 01", sb.Data)
	}
	if sb.Attr != efivar.AttrBootserviceAccess|efivar.AttrRuntimeAccess {
		t.Errorf("SecureBoot attr = 0x%x", sb.Attr)
	}
	if sb.Count != 0 || sb.PKIdx != 0 || sb.Time != nil {
		t.Errorf("SecureBoot count=%d pkidx=%d time=%v", sb.Count, sb.PKIdx, sb.Time)
	}

	bo := list.Get("BootOrder")
	if !bytes.Equal(bo.Data, []byte{1, 0, 0, 0, 5, 0}) || bo.Count != 3 {
		t.Errorf("BootOrder data=%x count=%d", bo.Data, bo.Count)
	}

	pk := list.Get("PK")
	if pk.PKIdx != 7 {
		t.Errorf("PK pkidx = %d, want 7", pk.PKIdx)
	}
	if pk.Time == nil || *pk.Time != time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC) {
		t.Errorf("PK time = %v", pk.Time)
	}
	if !bytes.Equal(pk.Data, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Errorf("PK data = %x", pk.Data)
	}
}

func TestVarListSkipsNonAddedState(t *testing.T) {
	a := mkVar(t, "VarA", guid.EfiGlobalVariable, efivar.AttrDefault, []byte("aaaa"))
	b := mkVar(t, "VarB", guid.EfiGlobalVariable, efivar.AttrDefault, []byte("bbbb"))

	blobA, err := a.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	blobA[2] = 0x3e // state: anything but VAR_ADDED
	blob, err := b.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}

	s, err := varstore.Parse(buildImage(t, append(blobA, blob...), 64))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	list := s.VarList()
	if list.Get("VarA") != nil {
		t.Error("VarA present although its state is not VAR_ADDED")
	}
	if !bytes.Equal(list.Get("VarB").Data, []byte("bbbb")) {
		t.Error("VarB not parsed correctly after skipped VarA")
	}
}

func TestVarListStopsAtUnflashed(t *testing.T) {
	img := buildImage(t, threeVars(t), 512)
	s, err := varstore.Parse(img)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	list := s.VarList()
	if len(list) != 3 {
		t.Errorf("got %d vars, want 3 (0xff tail must be ignored)", len(list))
	}
}

func TestRoundTrip(t *testing.T) {
	img := buildImage(t, threeVars(t), 512)

	s, err := varstore.Parse(img)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	list := s.VarList()

	// modify: delete BootOrder, add a CustomMode bool via defaults
	if !list.Delete("BootOrder") {
		t.Fatal("Delete(BootOrder) = false")
	}
	list.SetBool("CustomMode", false)

	s.SetVarList(list)

	out, err := s.MarshalBinary()
	if err != nil {
		t.Fatalf("BytesVarstore: %v", err)
	}
	if len(out) != len(img) {
		t.Errorf("rewritten image size = %d, want %d", len(out), len(img))
	}

	s2, err := varstore.Parse(out)
	if err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	list2 := s2.VarList()
	if list2.Get("BootOrder") != nil {
		t.Error("BootOrder still present after delete")
	}
	cm := list2.Get("CustomMode")
	if cm == nil {
		t.Fatal("CustomMode missing after round trip")
	}
	if cm.GUID != guid.EfiCustomModeEnable {
		t.Errorf("CustomMode guid = %s, want %s", cm.GUID, guid.EfiCustomModeEnable)
	}
	if !bytes.Equal(cm.Data, []byte{0x00}) {
		t.Errorf("CustomMode data = %x, want 00", cm.Data)
	}
	if !bytes.Equal(list2.Get("SecureBoot").Data, []byte{0x01}) {
		t.Error("SecureBoot data changed over round trip")
	}
	if out[len(out)-1] != 0xff {
		t.Error("variable area not 0xff filled up to the end")
	}
}

func TestFileIOAndProbe(t *testing.T) {
	img := buildImage(t, threeVars(t), 256)
	path := filepath.Join(t.TempDir(), "OVMF_VARS.fd")
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal(err)
	}

	ok, err := varstore.ProbeFile(path)
	if err != nil || !ok {
		t.Errorf("ProbeFile = %v, %v", ok, err)
	}

	s, err := varstore.ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	list := s.VarList()
	list.SetBool("SecureBoot", false)
	s.SetVarList(list)

	outPath := filepath.Join(t.TempDir(), "out.fd")
	if err := varstore.WriteFile(outPath, s); err != nil {
		t.Fatalf("WriteVarstore: %v", err)
	}
	s3, err := varstore.ParseFile(outPath)
	if err != nil {
		t.Fatalf("ParseFile(out): %v", err)
	}
	list3 := s3.VarList()
	if !bytes.Equal(list3.Get("SecureBoot").Data, []byte{0x00}) {
		t.Errorf("SecureBoot = %x after file round trip, want 00", list3.Get("SecureBoot").Data)
	}

	// a random file is not a varstore
	noise := filepath.Join(t.TempDir(), "noise.bin")
	if err := os.WriteFile(noise, bytes.Repeat([]byte{0x42}, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	ok, err = varstore.ProbeFile(noise)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Error("ProbeFile(noise) = true, want false")
	}
}

func TestFindNvDataWithFfsPrefix(t *testing.T) {
	img := buildImage(t, threeVars(t), 128)

	// prepend a small FFS firmware volume which must be skipped via its
	// length field
	const ffsLen = 2048
	prefix := make([]byte, ffsLen) //nolint:prealloc
	copy(prefix[16:], guid.Ffs.Bytes())
	binary.LittleEndian.PutUint64(prefix[32:], ffsLen)
	full := append(prefix, img...)

	if off := varstore.FindNvData(full); off != ffsLen {
		t.Errorf("FindNvData = %d, want %d", off, ffsLen)
	}
	if _, err := varstore.Parse(full); err != nil {
		t.Errorf("Parse with ffs prefix: %v", err)
	}
	if off := varstore.FindNvData(bytes.Repeat([]byte{0}, 4096)); off != -1 {
		t.Errorf("FindNvData(zeros) = %d, want -1", off)
	}
}

func TestCorruptImages(t *testing.T) {
	good := buildImage(t, threeVars(t), 64)

	tests := []struct {
		name   string
		mutate func(img []byte)
		want   string
	}{
		{"not a firmware volume", func(img []byte) {
			binary.LittleEndian.PutUint32(img[40:], 0xdeadbeef)
		}, "not a firmware volume"},
		{"wrong varstore guid", func(img []byte) {
			copy(img[testFVHeaderLen:], guid.Ffs.Bytes())
		}, "unknown varstore guid"},
		{"bad format", func(img []byte) {
			img[testFVHeaderLen+20] = 0x11
		}, "unknown varstore format"},
		{"bad state", func(img []byte) {
			img[testFVHeaderLen+21] = 0x11
		}, "unknown varstore state"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img := append([]byte(nil), good...)
			tc.mutate(img)
			_, err := varstore.Parse(img)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse error = %v, want substring %q", err, tc.want)
			}
		})
	}

	if _, err := varstore.Parse(bytes.Repeat([]byte{0xff}, 4096)); err == nil ||
		!strings.Contains(err.Error(), "varstore not found") {
		t.Errorf("Parse(erased flash) error = %v, want varstore not found", err)
	}
}

func TestVarstoreTooSmall(t *testing.T) {
	img := buildImage(t, threeVars(t), 16) // only 16 bytes of slack
	s, err := varstore.Parse(img)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	list := s.VarList()
	list.SetData("BigBlob", bytes.Repeat([]byte{0xaa}, 4096))
	s.SetVarList(list)
	if _, err := s.MarshalBinary(); err == nil ||
		!strings.Contains(err.Error(), "too small") {
		t.Errorf("BytesVarstore error = %v, want 'too small'", err)
	}
}
