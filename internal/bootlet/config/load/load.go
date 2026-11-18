// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package load

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ironcore-dev/metal-operator/internal/bootlet/config"
	"github.com/ironcore-dev/metal-operator/internal/configdrive"
	"github.com/ironcore-dev/metal-operator/internal/configdrive/reader"
)

func Config(ctx context.Context) (*config.Config, error) {
	data, err := os.ReadFile(configdrive.InitrdUserdataPath)
	if err == nil {
		cfg := &config.Config{}
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("unmarshalling config: %w", err)
		}
		return cfg, nil
	}

	rd, err := reader.Probe(ctx)
	if err != nil {
		return nil, fmt.Errorf("probing for config drive reader: %w", err)
	}
	defer func() { _ = rd.Close() }()

	// FileSystem.Open follows io/fs semantics and rejects paths with a leading slash.
	rc, err := rd.FileSystem().Open(strings.TrimPrefix(rd.UserdataPath(), "/"))
	if err != nil {
		return nil, fmt.Errorf("opening userdata: %w", err)
	}
	defer func() { _ = rc.Close() }()

	data, err = io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("reading userdata: %w", err)
	}
	cfg := &config.Config{}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("unmarshalling config: %w", err)
	}
	cfg.SourceDevice = rd.Device()
	return cfg, nil
}
