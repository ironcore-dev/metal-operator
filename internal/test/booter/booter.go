// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ironcore-dev/metal-operator/internal/xdhclient"
	"github.com/u-root/u-root/pkg/cmdline"
)

type Flags struct {
	ReportURL string
}

func parseFlags() (*Flags, error) {
	reportURL, ok := cmdline.Flag("reportURL")
	if !ok {
		return nil, fmt.Errorf("missing required flag --reportURL")
	}

	return &Flags{ReportURL: reportURL}, nil
}

func main() {
	flags, err := parseFlags()
	if err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}

	if err := run(flags); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func postBooted(ctx context.Context, reportURL string) error {
	body := struct {
		Booted bool
	}{Booted: true}
	reqData, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", reportURL, bytes.NewReader(reqData))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("do request: %w", err)
	}
	defer func() { _ = res.Body.Close() }()

	resData, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d (%s)", res.StatusCode, string(resData))
	}
	return nil
}

func run(flags *Flags) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	slog.Info("DHConfigure")
	if err := xdhclient.Configure(ctx, xdhclient.ConfigureOptions{}); err != nil {
		return fmt.Errorf("dhconfigure: %w", err)
	}

	slog.Info("Posting booted", "ReportURL", flags.ReportURL)

	t := time.NewTicker(1 * time.Second)
Loop:
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if err := postBooted(ctx, flags.ReportURL); err != nil {
				slog.Error("Posting booted", "error", err)
				continue
			}

			break Loop
		}
	}

	slog.Info("Posted booted", "ReportURL", flags.ReportURL)
	slog.Info("Parking")
	<-ctx.Done()
	return nil
}
