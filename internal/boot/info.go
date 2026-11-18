// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package boot

import (
	"context"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
)

type SystemInfo struct {
	LogicalCPUs  *int
	MemoryBytes  *int64
	StorageBytes *int64

	Manufacturer string
	Model        string
	SKU          string
	SerialNumber string
	BIOSVersion  string
}

type SystemInspector interface {
	SystemInfo(ctx context.Context, server *metalv1alpha1.Server) (*SystemInfo, error)
}
