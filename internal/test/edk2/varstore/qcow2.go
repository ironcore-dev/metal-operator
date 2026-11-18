// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package varstore

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

const (
	// qcow2Magic is the 'QFI\xfb' magic as a big-endian uint32.
	qcow2Magic = 0x514649fb
	// qcow2MaxSize limits the virtual disk size of qcow2 images we
	// accept as varstores (virt-firmware uses 256 MiB too).
	qcow2MaxSize = 256 << 20
)

// ProbeQcow2File reports whether the given file looks like a qcow2
// image holding an edk2 variable store (qcow2 magic, virtual size not
// larger than 256 MiB).
func ProbeQcow2File(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	header := make([]byte, 64)
	if _, err := io.ReadFull(f, header); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, err
	}
	magic := binary.BigEndian.Uint32(header[0:])
	size := binary.BigEndian.Uint64(header[24:])
	if magic != qcow2Magic || size > qcow2MaxSize {
		return false, nil
	}
	return true, nil
}

// qemuImg locates the qemu-img binary.
func qemuImg() (string, error) {
	path, err := exec.LookPath("qemu-img")
	if err != nil {
		return "", errors.New("qemu-img not found in PATH (required for qcow2 varstores)")
	}
	return path, nil
}

func runQemuImg(args ...string) error {
	tool, err := qemuImg()
	if err != nil {
		return err
	}
	cmd := exec.Command(tool, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("qemu-img %s failed: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}

// ParseQcow2File converts a qcow2 image to raw with qemu-img and parses
// it as an edk2 variable store.
func ParseQcow2File(path string) (*Edk2VarStore, error) {
	raw, err := os.CreateTemp("", "efivars-*.raw")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(raw.Name()) }()
	_ = raw.Close()

	if err := runQemuImg("convert", "-f", "qcow2", "-O", "raw", path, raw.Name()); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(raw.Name())
	if err != nil {
		return nil, err
	}
	store, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	store.filename = path
	return store, nil
}

func WriteQcow2File(path string, s *Edk2VarStore) error {
	data, err := Write(s)
	if err != nil {
		return err
	}

	raw, err := os.CreateTemp("", "efivars-*.raw")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(raw.Name()) }()
	if _, err := raw.Write(data); err != nil {
		_ = raw.Close()
		return err
	}
	if err := raw.Close(); err != nil {
		return err
	}
	return runQemuImg("convert", "-f", "raw", "-O", "qcow2",
		"-o", "cluster_size=4096", "-S", "4096", raw.Name(), path)
}
