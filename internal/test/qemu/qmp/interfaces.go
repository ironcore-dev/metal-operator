// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qmp

import (
	"context"
)

type Command interface {
	Execute() string
}

type Argser interface {
	Args() any
}

func Args(cmd Command) any {
	if a, ok := cmd.(Argser); ok {
		return a.Args()
	}
	return cmd
}

type Return any

type Executor interface {
	Execute(ctx context.Context, cmd Command) error
	Query(ctx context.Context, cmd Command, res Return) error
}
