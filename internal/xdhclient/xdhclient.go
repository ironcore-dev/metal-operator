// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package xdhclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/insomniacslk/dhcp/dhcpv6"
	"github.com/u-root/u-root/pkg/dhclient"
)

type ConfigureOptions struct {
	InterfaceName      string
	LinkUpTimeout      time.Duration
	DHCPRequestTimeout time.Duration
}

func Configure(ctx context.Context, opts ConfigureOptions) error {
	ifName := opts.InterfaceName
	if ifName == "" {
		ifName = "^e.*"
	}

	ifs, err := dhclient.Interfaces(ifName)
	if err != nil {
		allIfaces, _ := dhclient.Interfaces(".*")
		allIfaceNames := make([]string, 0, len(allIfaces))
		for _, iface := range allIfaces {
			allIfaceNames = append(allIfaceNames, fmt.Sprintf("%#+v", iface.Attrs()))
		}
		return fmt.Errorf("getting interfaces: %w (available interfaces %v)", err, allIfaceNames)
	}

	dhcpRequestTimeout := opts.DHCPRequestTimeout
	if dhcpRequestTimeout <= 0 {
		dhcpRequestTimeout = 15 * time.Second
	}

	linkUpTimeout := opts.LinkUpTimeout
	if linkUpTimeout <= 0 {
		linkUpTimeout = 30 * time.Second
	}

	var (
		errs       []error
		done       = make(chan struct{})
		closeOnce  sync.Once
		notifyDone = func() {
			closeOnce.Do(func() { close(done) })
		}
	)
	go func() {
		defer notifyDone()

		for res := range dhclient.SendRequests(ctx, ifs, true, true, dhclient.Config{
			Timeout: dhcpRequestTimeout,
			Retries: 5,
			V4ServerAddr: &net.UDPAddr{
				IP:   net.IPv4bcast,
				Port: dhcpv4.ServerPort,
			},
			V6ServerAddr: &net.UDPAddr{
				IP:   net.ParseIP("ff02::1:2"),
				Port: dhcpv6.DefaultServerPort,
			},
		}, linkUpTimeout) {
			if res.Err != nil {
				errs = append(errs, res.Err)
				continue
			}

			if err := res.Lease.Configure(); err != nil {
				errs = append(errs, err)
				continue
			}

			notifyDone()
		}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return errors.Join(errs...)
	}
}
