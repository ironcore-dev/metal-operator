// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

// Package guid implements EFI GUIDs and a database of well-known GUIDs.
//
// EFI uses a mixed-endian byte order for GUIDs on disk: the first three
// fields are stored little-endian while the canonical text form is
// big-endian (RFC 4122). The GUID type wraps github.com/google/uuid and
// implements encoding.BinaryMarshaler / encoding.BinaryUnmarshaler
// (EFI on-disk byte order) and encoding.TextMarshaler /
// encoding.TextUnmarshaler (canonical text form), so it can be used
// directly with Go's well-known encoding interfaces.
//
// This is a port of virt/firmware/efi/guids.py from the virt-firmware
// project (https://gitlab.com/kraxel/virt-firmware).
package guid

import (
	"encoding"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Compile-time checks for the well-known encoding interfaces.
var (
	_ encoding.BinaryMarshaler   = GUID{}
	_ encoding.BinaryUnmarshaler = (*GUID)(nil)
	_ encoding.TextMarshaler     = GUID{}
	_ encoding.TextUnmarshaler   = (*GUID)(nil)
	_ fmt.Stringer               = GUID{}
)

// Size is the binary size of a GUID in bytes.
const Size = 16

// GUID is a 128-bit EFI globally unique identifier.
type GUID uuid.UUID

// FromUUID converts a github.com/google/uuid UUID into a GUID.
func FromUUID(u uuid.UUID) GUID { return GUID(u) }

// UUID converts g to a github.com/google/uuid UUID.
func (g GUID) UUID() uuid.UUID { return uuid.UUID(g) }

// Parse parses a GUID in canonical text form
// ("8be4df61-93ca-11d2-aa0d-00e098032b8c" or "urn:uuid:..."), or the
// (case-insensitive) name of a well-known GUID such as "AuthVars" or
// "guid:AuthVars".
func Parse(s string) (GUID, error) {
	name := strings.TrimPrefix(s, "guid:")
	for g, n := range names {
		if strings.EqualFold(n, name) {
			return g, nil
		}
	}
	u, err := uuid.Parse(s)
	if err != nil {
		return GUID{}, fmt.Errorf("guid: cannot parse %q", s)
	}
	return FromUUID(u), nil
}

// MustParse parses s and panics on error.
func MustParse(s string) GUID {
	g, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return g
}

// New generates a new random GUID.
func New() GUID {
	return FromUUID(uuid.New())
}

// NewString generates a new random GUID and converts it to its string representation.
func NewString() string {
	return New().String()
}

// mustGUID builds a GUID from the canonical text form, panicking on error.
// Unlike MustParse it does not consult the well-known name table, which
// avoids an initialization cycle for the well-known GUIDs below.
func mustGUID(s string) GUID {
	return FromUUID(uuid.Must(uuid.Parse(s)))
}

// IsZero reports whether g is the all-zero GUID.
func (g GUID) IsZero() bool { return g == GUID{} }

// String returns the canonical RFC 4122 text form of g.
func (g GUID) String() string { return g.UUID().String() }

// Bytes returns the GUID in EFI mixed-endian on-disk byte order,
// suitable for embedding into firmware structures.
func (g GUID) Bytes() []byte {
	u := g.UUID()
	return []byte{
		u[3], u[2], u[1], u[0],
		u[5], u[4],
		u[7], u[6],
		u[8], u[9], u[10], u[11], u[12], u[13], u[14], u[15],
	}
}

// MarshalBinary implements encoding.BinaryMarshaler. It returns the EFI
// on-disk representation (mixed-endian, the layout of the EFI_GUID C
// struct).
func (g GUID) MarshalBinary() ([]byte, error) { return g.Bytes(), nil }

// UnmarshalBinary implements encoding.BinaryUnmarshaler for data in EFI
// mixed-endian byte order. At least Size bytes are required.
func (g *GUID) UnmarshalBinary(data []byte) error {
	if len(data) < Size {
		return fmt.Errorf("guid: binary representation too short (%d bytes)", len(data))
	}
	var u uuid.UUID
	u[0], u[1], u[2], u[3] = data[3], data[2], data[1], data[0]
	u[4], u[5] = data[5], data[4]
	u[6], u[7] = data[7], data[6]
	copy(u[8:], data[8:16])
	*g = FromUUID(u)
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (g GUID) MarshalText() ([]byte, error) { return []byte(g.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler. It accepts the
// canonical text form and well-known GUID names (see Parse).
func (g *GUID) UnmarshalText(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}
	*g = parsed
	return nil
}

// FromLE decodes a GUID from its EFI mixed-endian binary representation
// (the first Size bytes of data are used).
func FromLE(data []byte) (GUID, error) {
	var g GUID
	if err := g.UnmarshalBinary(data); err != nil {
		return GUID{}, err
	}
	return g, nil
}

// Name returns a human readable label for g: the name of a well-known
// GUID prefixed with "guid:" if known, otherwise the canonical string.
func Name(g GUID) string {
	if n, ok := names[g]; ok {
		return "guid:" + n
	}
	return g.String()
}

// Well-known GUIDs (see virt.firmware.efi.guids).
var (
	// firmware volumes
	Ffs          = mustGUID("8c8ce578-8a3d-4f1c-9935-896185c32dd3")
	NvData       = mustGUID("fff12b8d-7696-4c8b-a985-2747075b4f50")
	AuthVars     = mustGUID("aaf32c78-947b-439a-a180-2e144ec37792")
	LzmaCompress = mustGUID("ee4e5898-3914-4259-9d6e-dc7bd79403cf")
	ResetVector  = mustGUID("1ba0062e-c779-4582-8566-336ae8f78f09")

	OvmfPeiFv = mustGUID("6938079b-b503-4e3d-9d24-b28337a25806")
	OvmfDxeFv = mustGUID("7cb8bdc9-f8eb-4f34-aaea-3ee4af6516a1")

	// variable types
	EfiGlobalVariable          = mustGUID("8be4df61-93ca-11d2-aa0d-00e098032b8c")
	EfiImageSecurityDatabase   = mustGUID("d719b2cb-3d3a-4596-a3bc-dad00e67656f")
	EfiSecureBootEnableDisable = mustGUID("f0a30bc7-af08-4556-99c4-001009c93a44")
	EfiCustomModeEnable        = mustGUID("c076ec0c-7028-4399-a072-71ee5c448b9f")
	EfiMemoryTypeInformation   = mustGUID("4c19049f-4137-4dd3-9c10-8b97a83ffdfa")
	EfiCertDb                  = mustGUID("d9bee56e-75dc-49d9-b4d7-b534210f637a")
	EfiTlsCaCertificate        = mustGUID("fd2340d0-3dab-4349-a6c7-3b4f12b48eae")

	// signature list types
	EfiCertX509         = mustGUID("a5c059a1-94e4-4aa7-87b5-ab155c2bf072")
	EfiCertSha256       = mustGUID("c1c41626-504c-4092-aca9-41f936934328")
	EfiCertPkcs7        = mustGUID("4aafd29d-68df-49ee-8aa9-347d375665a7")
	EfiCertExternalMgmt = mustGUID("452e8ced-dfff-4b8c-ae01-5118862e682c")

	// signature owner
	MicrosoftVendor       = mustGUID("77fa9abd-0359-4d32-bd60-28f4e78f784b")
	OvmfEnrollDefaultKeys = mustGUID("a0baa8a3-041d-48a8-bc87-c36d121b5e3d")
	Shim                  = mustGUID("605dab50-e046-4300-abb6-3dd810dd8b23")
	LoaderInfo            = mustGUID("4a67b082-0a4c-41cf-b6c7-440b29bb8c4f")

	// ovmf metadata
	OvmfGuidList          = mustGUID("96b582de-1fb2-45f7-baea-a366c55a082d")
	SevHashTableBlock     = mustGUID("7255371f-3a3b-4b04-927b-1da6efa8d454")
	SevSecretBlock        = mustGUID("4c2eb361-7d9b-4cc3-8081-127c90d3d294")
	SevProcessorReset     = mustGUID("00f771de-1a7e-4fcb-890e-68c77e2fb44e")
	OvmfSevMetadataOffset = mustGUID("dc886566-984a-4798-a75e-5585a7bf67cc")
	TdxMetadataOffset     = mustGUID("e47a6535-984a-4798-865e-4685a7bf8ec2")
	IgvmMetadataOffset    = mustGUID("784fa70e-3176-4677-8a20-04b68699e374")

	// capsule
	FwMgrCapsule  = mustGUID("6dcbd5ed-e82d-4c44-bda1-7194199ad92a")
	SignedCapsule = mustGUID("4a3ca68b-7723-48fb-803d-578cc1fec44d")
)

var names = map[GUID]string{
	// firmware volumes
	Ffs:          "Ffs",
	NvData:       "NvData",
	AuthVars:     "AuthVars",
	LzmaCompress: "LzmaCompress",
	ResetVector:  "ResetVector",

	mustGUID("9e21fd93-9c72-4c15-8c4b-e77f1db2d792"): "FvMainCompact",
	mustGUID("df1ccef6-f301-4a63-9661-fc6030dcc880"): "SecMain",

	mustGUID("48db5e17-707c-472d-91cd-1613e7ef51b0"): "OvmfMainFv",
	OvmfPeiFv: "OvmfPeiFv",
	OvmfDxeFv: "OvmfDxeFv",
	mustGUID("763bed0d-de9f-48f5-81f1-3e90e1b1a015"): "OvmfSecFv",

	// variable types
	EfiGlobalVariable:          "EfiGlobalVariable",
	EfiImageSecurityDatabase:   "EfiImageSecurityDatabase",
	EfiSecureBootEnableDisable: "EfiSecureBootEnableDisable",
	EfiCustomModeEnable:        "EfiCustomModeEnable",

	mustGUID("eb704011-1402-11d3-8e77-00a0c969723b"): "MtcVendor",
	EfiMemoryTypeInformation:                         "EfiMemoryTypeInformation",
	mustGUID("4b47d616-a8d6-4552-9d44-ccad2e0f4cf9"): "IScsiConfig",
	EfiCertDb:           "EfiCertDb",
	EfiTlsCaCertificate: "EfiTlsCaCertificate",

	// protocols (also used for variables)
	mustGUID("59324945-ec44-4c0d-b1cd-9db139df070c"): "EfiIScsiInitiatorNameProtocol",
	mustGUID("9fb9a8a1-2f4a-43a6-889c-d0f7b6c47ad5"): "EfiDhcp6ServiceBindingProtocol",
	mustGUID("5b446ed1-e30b-4faa-871a-3654eca36080"): "EfiIp4Config2Protocol",
	mustGUID("937fe521-95ae-4d1a-8929-48bcd90ad31a"): "EfiIp6ConfigProtocol",

	// signature list types
	EfiCertX509:         "EfiCertX509",
	EfiCertSha256:       "EfiCertSha256",
	EfiCertPkcs7:        "EfiCertPkcs7",
	EfiCertExternalMgmt: "EfiCertExternalMgmt",

	// signature owner
	MicrosoftVendor:       "MicrosoftVendor",
	OvmfEnrollDefaultKeys: "OvmfEnrollDefaultKeys",
	Shim:                  "Shim",
	LoaderInfo:            "LoaderInfo",

	// ovmf metadata
	OvmfGuidList:          "OvmfGuidList",
	OvmfSevMetadataOffset: "OvmfSevMetadataOffset",
	TdxMetadataOffset:     "TdxMetadataOffset",
	IgvmMetadataOffset:    "IgvmMetadataOffset",
	SevHashTableBlock:     "SevHashTableBlock",
	SevSecretBlock:        "SevSecretBlock",
	SevProcessorReset:     "SevProcessorReset",

	// capsule
	FwMgrCapsule:  "FwMgrCapsule",
	SignedCapsule: "SignedCapsule",

	// misc
	{}: "Zero",
	mustGUID("ffffffff-ffff-ffff-ffff-ffffffffffff"): "NotValid",
}
