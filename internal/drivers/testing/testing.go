// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"reflect"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/task"
)

type FakeBootTarget struct {
	boot.Target
}

type FakeTargetControl struct {
	sync.Mutex

	Targets map[string]*FakeBootTarget
}

func NewFakeTargetControl() *FakeTargetControl {
	return &FakeTargetControl{
		Targets: make(map[string]*FakeBootTarget),
	}
}

func (c *FakeTargetControl) DeleteTarget(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) {
	c.Lock()
	defer c.Unlock()

	delete(c.Targets, server.Name)
	return task.Result{}, nil
}

func (c *FakeTargetControl) ApplyTarget(ctx context.Context, server *metalv1alpha1.Server, target boot.Target, mutate func() error) (task.Result, error) {
	c.Lock()
	defer c.Unlock()

	cur, ok := c.Targets[server.Name]
	if !ok {
		if err := mutate(); err != nil {
			return task.Result{}, err
		}
		c.Targets[server.Name] = &FakeBootTarget{target}
		return task.Result{}, nil
	}

	if reflect.DeepEqual(cur.Target, target) {
		return task.Result{}, nil
	}
	if err := mutate(); err != nil {
		return task.Result{}, err
	}
	c.Targets[server.Name] = &FakeBootTarget{target}
	return task.Result{}, nil
}

type FakeSystemInfo struct {
	boot.SystemInfo
}

type FakeSystemInspector struct {
	sync.Mutex
	SystemInfos map[string]*FakeSystemInfo
}

func NewFakeSystemInspector() *FakeSystemInspector {
	return &FakeSystemInspector{
		SystemInfos: make(map[string]*FakeSystemInfo),
	}
}

func (i *FakeSystemInspector) SystemInfo(ctx context.Context, server *metalv1alpha1.Server) (*boot.SystemInfo, error) {
	i.Lock()
	defer i.Unlock()

	info, ok := i.SystemInfos[server.Name]
	if !ok {
		return &boot.SystemInfo{}, nil
	}
	return &info.SystemInfo, nil
}

func (i *FakeSystemInspector) SetSystemInfo(serverName string, systemInfo boot.SystemInfo) {
	i.Lock()
	defer i.Unlock()

	i.SystemInfos[serverName] = &FakeSystemInfo{systemInfo}
}

type FakePowerState struct {
	boot.PowerState
}

type FakePowerControl struct {
	sync.Mutex
	PowerStates map[string]*FakePowerState
}

func NewFakePowerControl() *FakePowerControl {
	return &FakePowerControl{
		PowerStates: make(map[string]*FakePowerState),
	}
}

func (c *FakePowerControl) Reboot(ctx context.Context, server *metalv1alpha1.Server) error {
	c.Lock()
	defer c.Unlock()

	c.PowerStates[server.Name] = &FakePowerState{PowerState: boot.PowerStateOn}
	return nil
}

func boolToPowerState(powerState bool) boot.PowerState {
	if powerState {
		return boot.PowerStateOn
	}
	return boot.PowerStateOff
}

func (c *FakePowerControl) ApplyPower(ctx context.Context, server *metalv1alpha1.Server, powerState bool, mutate func() error) (task.Result, error) {
	c.Lock()
	defer c.Unlock()

	state, ok := c.PowerStates[server.Name]
	if !ok {
		if err := mutate(); err != nil {
			return task.Result{}, err
		}
		c.PowerStates[server.Name] = &FakePowerState{boolToPowerState(powerState)}
		return task.Result{}, nil
	}

	if state.PowerState == boolToPowerState(powerState) {
		return task.Result{}, nil
	}
	if err := mutate(); err != nil {
		return task.Result{}, err
	}
	state.PowerState = boolToPowerState(powerState)
	return task.Result{}, nil
}

func (c *FakePowerControl) PowerState(ctx context.Context, server *metalv1alpha1.Server) (boot.PowerState, error) {
	c.Lock()
	defer c.Unlock()

	state, ok := c.PowerStates[server.Name]
	if !ok {
		return boot.PowerStateUnknown, nil
	}
	return state.PowerState, nil
}

func (c *FakePowerControl) PowerStateOf(serverName string) func() boot.PowerState {
	return func() boot.PowerState {
		c.Lock()
		defer c.Unlock()
		state, ok := c.PowerStates[serverName]
		if !ok {
			return ""
		}
		return state.PowerState
	}
}

func (c *FakePowerControl) SetPowerState(serverName string, powerState boot.PowerState) {
	c.Lock()
	defer c.Unlock()

	c.PowerStates[serverName] = &FakePowerState{powerState}
}

type FakeConfigDrive struct {
	boot.ConfigDrive
}

type FakeConfigDriveControl struct {
	sync.Mutex

	ConfigDriveSupport map[string]bool
	ConfigDrives       map[string]*FakeConfigDrive
}

func NewFakeConfigDriveControl() *FakeConfigDriveControl {
	return &FakeConfigDriveControl{
		ConfigDriveSupport: make(map[string]bool),
		ConfigDrives:       make(map[string]*FakeConfigDrive),
	}
}

func (c *FakeConfigDriveControl) SupportsConfigDrive(ctx context.Context, server *metalv1alpha1.Server) (bool, error) {
	c.Lock()
	defer c.Unlock()

	support, ok := c.ConfigDriveSupport[server.Name]
	if !ok {
		return true, nil
	}
	return support, nil
}

func (c *FakeConfigDriveControl) DeleteConfigDrive(ctx context.Context, server *metalv1alpha1.Server) (task.Result, error) {
	c.Lock()
	defer c.Unlock()

	delete(c.ConfigDriveSupport, server.Name)
	return task.Result{}, nil
}

func (c *FakeConfigDriveControl) ApplyConfigDrive(ctx context.Context, server *metalv1alpha1.Server, configDrive boot.ConfigDrive, mutate func() error) (task.Result, error) {
	c.Lock()
	defer c.Unlock()

	cur, ok := c.ConfigDrives[server.Name]
	if !ok {
		if err := mutate(); err != nil {
			return task.Result{}, err
		}
		c.ConfigDrives[server.Name] = &FakeConfigDrive{configDrive}
		return task.Result{}, nil
	}
	if reflect.DeepEqual(cur.ConfigDrive, configDrive) {
		return task.Result{}, nil
	}
	if err := mutate(); err != nil {
		return task.Result{}, err
	}
	c.ConfigDrives[server.Name] = &FakeConfigDrive{configDrive}
	return task.Result{}, nil
}
