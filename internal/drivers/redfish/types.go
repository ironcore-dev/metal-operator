// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"context"

	"github.com/stmcginnis/gofish/schemas"
)

type DialOptions struct {
	Username    string
	Password    string
	InsecureTLS bool
}

// hasCredentials reports whether any credentials are set. A half-configured pair (e.g. only a password)
// still counts, so it surfaces as a login error instead of silently falling back to unauthenticated access.
func (o DialOptions) hasCredentials() bool {
	return o.Username != "" || o.Password != ""
}

type Dialer interface {
	Dial(ctx context.Context, addr string, opts DialOptions) (Client, error)
}

type Client interface {
	Systems(ctx context.Context) ([]*schemas.ComputerSystem, error)
	Close() error
}
