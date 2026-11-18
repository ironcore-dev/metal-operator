// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qmp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/digitalocean/go-qemu/qmp"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/node"
)

type executor struct {
	mon qmp.Monitor
}

func NewExecutor(mon qmp.Monitor) Executor {
	return &executor{
		mon: mon,
	}
}

func (e *executor) execute(_ context.Context, cmd Command) ([]byte, error) {
	execute := cmd.Execute()
	args := Args(cmd)

	data, err := node.MarshalJSON(struct {
		Execute   string `json:"execute"`
		Arguments any    `json:"arguments,omitempty"`
	}{Execute: execute, Arguments: args})
	if err != nil {
		return nil, fmt.Errorf("marshaling %T command: %w", cmd, err)
	}

	res, err := e.mon.Run(data)
	if err != nil {
		return nil, fmt.Errorf("running %s (args %#+v): %w", execute, args, err)
	}
	return res, nil
}

func (e *executor) Execute(ctx context.Context, cmd Command) error {
	_, err := e.execute(ctx, cmd)
	return err
}

func (e *executor) Query(ctx context.Context, cmd Command, ret Return) error {
	data, err := e.execute(ctx, cmd)
	if err != nil {
		return err
	}

	res := &struct {
		Return json.RawMessage `json:"return"`
	}{}
	if err := json.Unmarshal(data, res); err != nil {
		return fmt.Errorf("unmarshaling result: %w", err)
	}
	if err := json.Unmarshal(res.Return, &ret); err != nil {
		return fmt.Errorf("unmarshaling return: %w", err)
	}
	return nil
}
