// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"

	"github.com/ironcore-dev/metal-operator/internal/blob"
	"github.com/ironcore-dev/metal-operator/internal/iso"
	"github.com/ironcore-dev/metal-operator/internal/uki"
	"github.com/spf13/pflag"
)

type ISOBuilderOptions struct {
	LimineBIOSSys string
	LimineBIOSCD  string
}

func (o *ISOBuilderOptions) AddFlags(fs *pflag.FlagSet) {
	fs.StringVar(&o.LimineBIOSSys, "limine-bios-sys", o.LimineBIOSSys, "Path to a limine BIOS system image.")
	fs.StringVar(&o.LimineBIOSCD, "limine-bios-cd", o.LimineBIOSCD, "Path to a limine El Torito boot image.")
}

func (o *ISOBuilderOptions) Build(ukiBuilder *uki.Builder) (*iso.Builder, error) {
	biosSys, err := blob.SizedFromFile(o.LimineBIOSSys)
	if err != nil {
		return nil, fmt.Errorf("opening limine bios system image: %w", err)
	}

	biosCD, err := blob.SizedFromFile(o.LimineBIOSCD)
	if err != nil {
		return nil, fmt.Errorf("opening limine el torito boot image: %w", err)
	}

	return iso.NewBuilder(iso.BuilderOpts{
		BIOSSys:    biosSys,
		BIOSCD:     biosCD,
		UKIBuilder: ukiBuilder,
	})
}
