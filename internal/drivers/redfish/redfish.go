// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import k8sclient "sigs.k8s.io/controller-runtime/pkg/client"

type Driver struct {
	dialer Dialer

	Target          *TargetControl
	Power           *PowerControl
	ConfigDrive     *ConfigDriveControl
	SystemInspector *SystemInspector
}

func New(client k8sclient.Client, dialer Dialer) *Driver {
	return &Driver{
		dialer:          dialer,
		Target:          NewBootControl(client, dialer),
		Power:           NewPowerControl(client, dialer),
		ConfigDrive:     NewConfigDriveControl(client, dialer),
		SystemInspector: NewSystemInspector(client, dialer),
	}
}
