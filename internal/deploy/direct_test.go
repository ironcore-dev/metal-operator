// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	boottesting "github.com/ironcore-dev/metal-operator/internal/boot/testing"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	deploytesting "github.com/ironcore-dev/metal-operator/internal/deploy/testing"
	drivertesting "github.com/ironcore-dev/metal-operator/internal/drivers/testing"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("DefaultDirectDeployer", func() {
	var (
		networkProvider     *boottesting.FakeNetworkProvider
		configDriveProvider *boottesting.FakeConfigDriveProvider
		configDriveControl  *drivertesting.FakeConfigDriveControl
		targetProvider      *boottesting.FakeTargetProvider
		targetControl       *drivertesting.FakeTargetControl
		powerControl        *drivertesting.FakePowerControl
		records             *deploytesting.FakeRecords
	)
	BeforeEach(func() {
		networkProvider = boottesting.NewFakeNetworkProvider()
		configDriveProvider = boottesting.NewFakeConfigDriveProvider()
		configDriveControl = drivertesting.NewFakeConfigDriveControl()
		targetProvider = boottesting.NewFakeTargetProvider()
		targetControl = drivertesting.NewFakeTargetControl()
		powerControl = drivertesting.NewFakePowerControl()
		records = deploytesting.NewFakeRecords()
	})

	It("should deploy a server", func(ctx SpecContext) {
		bootMode := metalv1alpha1.BootModeEFI
		server := &metalv1alpha1.Server{
			Name: "server",
			Spec: metalv1alpha1.ServerSpec{BootMode: &bootMode},
		}
		metadata := boot.ServerClaimMetadata{
			Namespace: "default",
			Name:      "claim",
			UID:       types.UID("claim-uid"),
		}
		cfg := deploy.DirectConfig{
			Metadata:  metadata,
			ImageRef:  "registry.example/image:latest",
			UserData:  []byte("user-data"),
			Hostname:  "server",
			Cmdline:   "console=ttyS0",
			Args:      "--arg",
			OSRelease: "linux",
		}

		deployer := deploy.NewDirectDeployer(deploy.DirectDeployerOptions{
			NetworkProvider: networkProvider,
			TargetProviderResolver: boot.NewTargetProviderResolver(bootMode, map[metalv1alpha1.BootMode]boot.TargetProvider{
				bootMode: targetProvider,
			}),
			TargetControl:       targetControl,
			PowerControl:        powerControl,
			ConfigDriveProvider: configDriveProvider,
			ConfigDriveControl:  configDriveControl,
		})

		result, err := deployer.Deploy(ctx, server, records, cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Done()).To(BeTrue())

		network := networkProvider.Networks[server.Name]
		Expect(network).NotTo(BeNil())
		Expect(network.Config).To(Equal(boot.NetworkConfig{Metadata: metadata}))
		configDrive := configDriveProvider.ConfigDrives[server.Name]
		Expect(configDrive).NotTo(BeNil())
		Expect(configDrive.Config).To(Equal(boot.ConfigDriveConfig{
			Metadata: metadata,
			Hostname: cfg.Hostname,
			UserData: cfg.UserData,
			Network:  network,
		}))
		Expect(configDriveControl.ConfigDrives[server.Name].ConfigDrive).To(BeIdenticalTo(configDrive))
		target := targetProvider.Targets[server.Name]
		Expect(target).NotTo(BeNil())
		Expect(target.Config).To(Equal(boot.TargetConfig{
			Metadata:  metadata,
			ImageRef:  cfg.ImageRef,
			Cmdline:   cfg.Cmdline,
			Args:      cfg.Args,
			OSRelease: cfg.OSRelease,
		}))
		Expect(targetControl.Targets[server.Name].Target).To(BeIdenticalTo(target))
		Expect(powerControl.PowerStates[server.Name].PowerState).To(Equal(boot.PowerStateOn))
		Expect(records.Values).To(HaveKey(metalv1alpha1.MarkerBooted))
	})
})
