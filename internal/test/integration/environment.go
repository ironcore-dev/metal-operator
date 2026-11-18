// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ironcore-dev/metal-operator/internal/test/integration/load"
)

type Environment struct {
	// BinaryAssetsDirectory is an optional path to a pre-existing binary assets directory.
	BinaryAssetsDirectory string
	// DownloadBinaryAssets will prompt the environment to download the binary assets.
	DownloadBinaryAssets bool
}

type Config struct {
	// IPXEEFI is the path pointing to the IPXE EFI file.
	IPXEEFI string

	// Stub is the path pointing to the architecture stub for UKIs.
	Stub string

	// LimineBIOSSys is the path pointing to the limine BIOS file.
	LimineBIOSSys string
	// LimineBIOSCD is the path pointing to the limine CD file.
	LimineBIOSCD string

	// CirrOSDisk is the path to a qcow2 image for CirrOS.
	CirrOSDisk string
}

func (e *Environment) Load(ctx context.Context) (*Config, error) {
	var dir string
	if e.DownloadBinaryAssets {
		loadDir, err := load.Load(ctx, e.BinaryAssetsDirectory, load.Config{})
		if err != nil {
			return nil, err
		}

		dir = loadDir
	} else {
		dir = e.BinaryAssetsDirectory
	}

	cfg := Config{}
	parts := []struct {
		p    *string
		path string
	}{
		{&cfg.IPXEEFI, "ipxe.efi"},
		{&cfg.Stub, "stub"},
		{&cfg.LimineBIOSSys, "limine-bios.sys"},
		{&cfg.LimineBIOSCD, "limine-bios-cd.bin"},
		{&cfg.CirrOSDisk, "cirros.qcow2"},
	}
	for _, part := range parts {
		path, err := filepath.Abs(filepath.Join(dir, part.path))
		if err != nil {
			return nil, fmt.Errorf("getting absolute path for %s: %v", part.path, err)
		}

		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("stat %s: %v", part.path, err)
		}

		*part.p = path
	}
	return &cfg, nil
}
