// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	goflag "flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ironcore-dev/metal-operator/internal/test/integration/load"
	flag "github.com/spf13/pflag"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

type Print string

const (
	PrintConfig Print = "config"
	PrintPath   Print = "path"
)

func run(ctx context.Context, binDir string, cfg load.Config, p Print) error {
	dir, err := load.Load(ctx, binDir, cfg)
	if err != nil {
		return fmt.Errorf("loading: %w", err)
	}

	switch p {
	case PrintConfig:
		data, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil {
			return fmt.Errorf("reading config.json: %w", err)
		}
		fmt.Println(string(data))
		return nil
	case PrintPath:
		fmt.Print(dir)
		return nil
	default:
		return fmt.Errorf("unknown print option %q", p)
	}
}

func main() {
	var (
		binDir string
		p      Print
		cfg    load.Config
	)

	flag.StringVar(&binDir, "bin-dir", binDir, "directory to store binary assets.")
	flag.StringVarP((*string)(&p), "print", "p", string(PrintConfig), "what to print after fetching (overview, path)")
	flag.StringVar(&cfg.IPXEVersion, "ipxe-version", cfg.IPXEVersion, "ipxe version to load")
	flag.StringVar(&cfg.AlpineVersion, "alpine-version", cfg.AlpineVersion, "alpine version to use for stub")
	flag.StringVar(&cfg.LimineVersion, "limine-version", cfg.LimineVersion, "limine version to load")
	flag.StringVar(&cfg.CirrOSVersion, "cirros-version", cfg.CirrOSVersion, "cirros version to load")

	goFlags := goflag.NewFlagSet("", goflag.ExitOnError)
	zapOpts := zap.Options{
		Development: true,
	}
	zapOpts.BindFlags(goFlags)
	flag.CommandLine.AddGoFlagSet(goFlags)

	flag.Parse()

	ctx := ctrl.SetupSignalHandler()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&zapOpts)))

	if err := run(ctx, binDir, load.Config{}, p); err != nil {
		ctrl.Log.Error(err, "Error running")
		os.Exit(1)
	}
}
