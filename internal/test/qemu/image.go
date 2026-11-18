// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"fmt"
	"os/exec"
)

type CreateQCOW2DiskOptions struct {
	Size string
}

type CreateQCOW2DiskOption func(*CreateQCOW2DiskOptions)

func WithSizeMB(sizeMB int64) CreateQCOW2DiskOption {
	return func(args *CreateQCOW2DiskOptions) {
		args.Size = fmt.Sprintf("%dM", sizeMB)
	}
}

func CreateQCOW2Disk(filename string, opts ...CreateQCOW2DiskOption) error {
	cOpts := &CreateQCOW2DiskOptions{}
	for _, opt := range opts {
		opt(cOpts)
	}

	args := []string{
		"create",
		"-f", "qcow2",
		filename,
	}
	if cOpts.Size != "" {
		args = append(args, cOpts.Size)
	}

	cmd := exec.Command("qemu-img", args...)
	res, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("creating qcow2 disk: %w (output: %s)", err, string(res))
	}
	return nil
}
