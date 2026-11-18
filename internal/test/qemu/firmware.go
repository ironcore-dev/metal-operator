// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Firmware locates the OVMF/edk2 pflash images.
type Firmware struct {
	// Code is the read-only firmware code image (e.g. edk2-aarch64-code.fd).
	Code string
	// VarsTemplate is a writable NVRAM vars template that is copied per-VM.
	// It may be empty when the platform ships no matching vars file, in which
	// case a zero-filled vars file the size of Code is created.
	VarsTemplate string
	// VarsSize overrides the size of a synthesized vars file (bytes). When 0
	// and VarsTemplate is empty, the size of Code is used (the edk2 pflash
	// convention on this platform).
	VarsSize int64
}

// homebrewFirmwareDir is where QEMU installed via Homebrew keeps edk2 images on
// this platform. Kept as the first search location; distro paths follow.
var firmwareSearchDirs = []string{
	"/opt/homebrew/share/qemu",
	"/usr/local/share/qemu",
	"/usr/share/qemu",
	"/usr/share/edk2/x64",
	"/usr/share/OVMF",
}

// GetFirmware locates the code image (and a matching vars template if one
// exists) for the given arch across known install locations.
func GetFirmware(arch string) (Firmware, error) {
	preset, ok := archPresetByArch[arch]
	if !ok {
		return Firmware{}, fmt.Errorf("unknown firmware %q", arch)
	}

	for _, dir := range firmwareSearchDirs {
		for _, name := range preset.firmwareCodeNames {
			code := filepath.Join(dir, name)
			stat, err := os.Stat(code)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					return Firmware{}, fmt.Errorf("stat %s: %w", code, err)
				}
				continue
			}

			vars, err := detectVars(dir, preset.firmwareVarsNames)
			if err != nil {
				return Firmware{}, fmt.Errorf("detecting vars for %q: %w", code, err)
			}
			if vars != "" {
				return Firmware{
					Code:         code,
					VarsTemplate: vars,
				}, nil
			}
			return Firmware{
				Code:     code,
				VarsSize: stat.Size(),
			}, nil
		}
	}
	return Firmware{}, fmt.Errorf("no ovmf/edk2 code image found for arch %q in %v (set Firmware.Code)", arch, firmwareSearchDirs)
}

func detectVars(dir string, names []string) (string, error) {
	for _, n := range names {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("stat %s: %w", p, err)
			}
			continue
		}
		return p, nil
	}
	return "", nil
}

// CreateVars instantiates vars according to the Firmware specification at the given location.
// If the VarsTemplate is present, it will be used.
// Otherwise, a file with the specified vars size will be created & truncated, overriding anything present.
func CreateVars(fw Firmware, filename string) error {
	if fw.VarsTemplate != "" {
		return copyFile(fw.VarsTemplate, filename)
	}

	// No template: create a zero-filled file matching the code image size,
	// which is the edk2 pflash pairing convention on this platform.
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := f.Truncate(fw.VarsSize); err != nil {
		return fmt.Errorf("size vars file: %w", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
