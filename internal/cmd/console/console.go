// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"
	"fmt"
	"net/url"

	"github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/drivers/redfish"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type Config struct {
	BMCHost  string
	Username string
	Password string
}

func GetConfigForServerName(ctx context.Context, c client.Client, serverName string) (*Config, error) {
	server := &v1alpha1.Server{}
	if err := c.Get(ctx, client.ObjectKey{Name: serverName}, server); err != nil {
		return nil, fmt.Errorf("failed to get server %q: %w", serverName, err)
	}

	addr, opts, err := redfish.DialDataFromServer(ctx, c, server)
	if err != nil {
		return nil, err
	}

	u, err := url.ParseRequestURI(addr)
	if err != nil {
		return nil, err
	}

	return &Config{
		BMCHost:  u.Hostname(),
		Username: opts.Username,
		Password: opts.Password,
	}, nil
}
