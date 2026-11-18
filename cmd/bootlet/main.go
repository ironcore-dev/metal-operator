// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"

	"github.com/go-logr/logr"
	"github.com/ironcore-dev/metal-operator/internal/bootlet"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/agent"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/config"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/config/load"
	"github.com/ironcore-dev/metal-operator/internal/xdhclient"
	"github.com/u-root/u-root/pkg/ulog"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
)

func run(log logr.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ctx = logf.IntoContext(ctx, log)

	cfg, r, err := setup(ctx)
	if err != nil {
		log.Error(err, "Setup failed")
		select {}
	}

	if err := execute(ctx, r, cfg); err != nil {
		r.Transition(agent.PhaseFinal,
			agent.WithStatus(agent.StatusFailure),
			agent.WithMessage(err.Error()),
		)
		log.Error(err, "Execute failed")
	} else {
		log.Info("Execute succeeded")
		r.Transition(agent.PhaseFinal, agent.WithStatus(agent.StatusSuccess))
	}

	select {}
}

func setup(ctx context.Context) (*config.Config, *agent.Reporter, error) {
	log := logf.FromContext(ctx)

	if err := xdhclient.Configure(ctx, xdhclient.ConfigureOptions{}); err != nil {
		return nil, nil, fmt.Errorf("configuring networking: %w", err)
	}

	cfg, err := load.Config(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("loading config: %w", err)
	}

	r := agent.NewReporter(
		log.WithName("agent"),
		agent.NewClient(cfg.BaseURL, agent.BearerAuth(cfg.Token)),
	)

	go r.Start(ctx)

	return cfg, r, nil
}

func execute(ctx context.Context, r *agent.Reporter, cfg *config.Config) error {
	log := logf.FromContext(ctx)

	log.Info("Initializing bootlet")
	b, err := bootlet.New(cfg)
	if err != nil {
		return fmt.Errorf("initializing bootlet: %w", err)
	}

	log.Info("Resolving device")
	r.Transition("ResolveDevice")
	dev, err := b.ResolveDevice(ctx)
	if err != nil {
		return fmt.Errorf("resolving device: %w", err)
	}
	log.Info("Resolved device", "device", dev)

	log.Info("Provisioning image")
	r.Transition("ProvisionImage")
	if err := b.ProvisionImage(ctx, dev); err != nil {
		return fmt.Errorf("provisioning image: %w", err)
	}
	log.Info("Provisioned image")

	log.Info("Provisioning config drive")
	r.Transition("ProvisionConfigDrive")
	if err := b.ProvisionConfigDrive(ctx, dev); err != nil {
		return fmt.Errorf("provisioning config drive: %w", err)
	}
	log.Info("Provisioned config drive")

	return nil
}

type ulogWriter struct{}

func (ulogWriter) Write(p []byte) (n int, err error) {
	ulog.Log.Printf(string(p))
	return len(p), nil
}

func main() {
	zapLogger := zap.New(
		zap.WriteTo(ulogWriter{}),
		zap.UseDevMode(true),
	)
	logf.SetLogger(zapLogger)
	run(logf.Log)
}
