// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"context"
	"fmt"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/ptrs"
	k8sclient "sigs.k8s.io/controller-runtime/pkg/client"
)

type SystemInspector struct {
	client k8sclient.Client
	dialer Dialer
}

func NewSystemInspector(client k8sclient.Client, dialer Dialer) *SystemInspector {
	return &SystemInspector{
		client: client,
		dialer: dialer,
	}
}

func (i *SystemInspector) SystemInfo(ctx context.Context, server *metalv1alpha1.Server) (*boot.SystemInfo, error) {
	system, bmcClient, err := ConnectToSystem(ctx, i.client, i.dialer, server)
	if err != nil {
		return nil, err
	}
	defer func() { _ = bmcClient.Close() }()

	info := &boot.SystemInfo{}

	if ct := system.ProcessorSummary.LogicalProcessorCount; ct != nil {
		info.LogicalCPUs = new(int(*ct))
	}
	if system.MemorySummary.TotalSystemMemoryGiB != nil {
		info.MemoryBytes = new(int64(ptrs.DerefOrZero(system.MemorySummary.TotalSystemMemoryGiB)))
	}

	storageResources, err := system.Storage()
	if err != nil {
		return nil, fmt.Errorf("get storage: %w", err)
	}

	var (
		seenDrives   = make(map[string]struct{})
		storageBytes int64
	)
	for _, storage := range storageResources {
		drives, err := storage.Drives()
		if err != nil {
			return nil, fmt.Errorf("get drives for storage %q: %w", storage.ID, err)
		}

		for _, drive := range drives {
			if drive == nil {
				continue
			}
			capacityBytes := ptrs.DerefOrZero(drive.CapacityBytes)
			if capacityBytes <= 0 {
				continue
			}

			if drive.ODataID != "" {
				if _, seen := seenDrives[drive.ODataID]; seen {
					continue
				}
				seenDrives[drive.ODataID] = struct{}{}
			}

			storageBytes += int64(capacityBytes)
		}
	}
	info.StorageBytes = &storageBytes

	info.BIOSVersion = system.BiosVersion
	info.Manufacturer = system.Manufacturer
	info.SKU = system.SKU
	info.Model = system.Model
	info.SerialNumber = system.SerialNumber

	return info, nil
}
