// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"

	"github.com/ironcore-dev/metal-operator/internal/blob"
	"github.com/ironcore-dev/metal-operator/internal/uki"
	"github.com/spf13/pflag"
)

type UKIBuilderOptions struct {
	UKIStubs map[string]string
}

func (o *UKIBuilderOptions) AddFlags(fs *pflag.FlagSet) {
	fs.StringToStringVar(&o.UKIStubs, "uki-stub", o.UKIStubs, "Architecture to UKI stub path.")
}

func (o *UKIBuilderOptions) Build() (*uki.Builder, error) {
	stubs := make(map[string]blob.Sized, len(o.UKIStubs))
	for arch, stubPath := range o.UKIStubs {
		stub, err := blob.SizedFromFile(stubPath)
		if err != nil {
			return nil, fmt.Errorf("opening stub %s: %w", stubPath, err)
		}

		stubs[arch] = stub
	}

	return uki.NewBuilder(stubs), nil
}
