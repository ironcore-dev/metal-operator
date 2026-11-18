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
	"github.com/ironcore-dev/metal-operator/internal/task"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/types"
)

var _ = Describe("DefaultDiskDeployer", func() {
	var (
		networkProvider  *boottesting.FakeNetworkProvider
		targetControl    *drivertesting.FakeTargetControl
		powerControl     *drivertesting.FakePowerControl
		directDeployer   *deploytesting.FakeDirectDeployer
		agentProvider    *deploytesting.FakeAgentProvider
		records          *deploytesting.FakeRecords
		defaultAgentSpec deploytesting.FakeAgentSpec
	)

	BeforeEach(func() {
		networkProvider = boottesting.NewFakeNetworkProvider()
		targetControl = drivertesting.NewFakeTargetControl()
		powerControl = drivertesting.NewFakePowerControl()
		directDeployer = deploytesting.NewFakeDirectDeployer()
		agentProvider = deploytesting.NewFakeAgentProvider()
		defaultAgentSpec = deploytesting.FakeAgentSpec{
			ImageRef:  "registry.example/agent:latest",
			Cmdline:   "agent-cmdline",
			Args:      "agent-args",
			OSRelease: "agent-osrelease",
			Hostname:  "agent",
			UserData:  []byte("agent-user-data"),
		}
		records = deploytesting.NewFakeRecords()
	})

	It("should deploy a disk image", func(ctx SpecContext) {
		server := &metalv1alpha1.Server{Name: "server"}
		metadata := boot.ServerClaimMetadata{
			Namespace: "default",
			Name:      "claim",
			UID:       types.UID("claim-uid"),
		}
		provisionHandle := deploytesting.FakeProvisionHandle{
			ServerName:           server.Name,
			ServerClaimNamespace: metadata.Namespace,
			ServerClaimName:      metadata.Name,
		}
		cfg := deploy.DiskConfig{
			Metadata: metadata,
			ImageRef: "registry.example/disk:latest",
			Hostname: "server",
			UserData: []byte("user-data"),
		}
		agentProvider.Specs[server.Name] = &defaultAgentSpec
		agentProvider.Completions[provisionHandle] = task.Result{Pending: true}
		deployer := deploy.NewDiskDeployer(deploy.DiskDeployerOptions{
			NetworkProvider: networkProvider,
			TargetControl:   targetControl,
			PowerControl:    powerControl,
			DirectDeployer:  directDeployer,
			AgentProvider:   agentProvider,
		})

		By("deploying the desired config")
		result, err := deployer.Deploy(ctx, server, records, cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Pending).To(BeTrueBecause("the agent provider indicates pending"))

		By("verifying the network provider networks")
		network := networkProvider.Networks[server.Name]
		Expect(network).To(Equal(&boottesting.FakeNetwork{
			Config: boot.NetworkConfig{
				Metadata: metadata,
			},
		}))

		By("verifying the agent provisions")
		Expect(agentProvider.Provisions[server.Name]).To(Equal(&deploytesting.FakeAgentProvision{
			Records: records,
			Config: deploy.AgentConfig{
				Metadata: metadata,
				ImageRef: cfg.ImageRef,
				ConfigDrive: &deploy.AgentConfigDriveConfig{
					Hostname: cfg.Hostname,
					UserData: cfg.UserData,
					Network:  network,
				},
			},
		}))

		By("verifying the direct deployment")
		deployment := directDeployer.Deployments[server.Name]
		Expect(deployment).To(Equal(&deploytesting.FakeDirectDeployment{
			Markers: records,
			Config: deploy.DirectConfig{
				Metadata:  metadata,
				ImageRef:  defaultAgentSpec.ImageRef,
				UserData:  defaultAgentSpec.UserData,
				Hostname:  defaultAgentSpec.Hostname,
				Cmdline:   defaultAgentSpec.Cmdline,
				Args:      defaultAgentSpec.Args,
				OSRelease: defaultAgentSpec.OSRelease,
			},
		}))

		By("setting the agent deployment to completed")
		agentProvider.Completions[provisionHandle] = task.Result{}

		By("continuing the deployment")
		result, err = deployer.Deploy(ctx, server, records, cfg)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Done()).To(BeTrueBecause("the agent provider is done"))

		By("verifying the agent deployment is gone")
		Expect(agentProvider.Provisions).NotTo(HaveKey(server.Name))

		By("verifying the power & target control")
		Expect(powerControl.PowerStates[server.Name].PowerState).To(Equal(boot.PowerStateOn))
		Expect(targetControl.Targets[server.Name].Target).To(Equal(&boot.LocalDiskTarget{}))

		By("inspecting the records")
		Expect(records.Values).To(SatisfyAll(
			HaveKey(metalv1alpha1.MarkerProvisioned),
			HaveKey(metalv1alpha1.MarkerBooted),
			HaveKey(metalv1alpha1.MarkerDiskRebooted),
		))
	})
})
