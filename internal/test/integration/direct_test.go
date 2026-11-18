// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	uroot "github.com/ironcore-dev/ironcore-image/v2/image/builder/u-root"
	"github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/test/hostalias"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor/driver/qemu"
	redfishapi "github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
	redfishsvc "github.com/ironcore-dev/metal-operator/internal/test/redfish/service"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"oras.land/oras-go/v2"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

func BuildBooter(ctx SpecContext, target oras.Target, tag string) {
	By("building the booter")
	desc, err := uroot.BuildWithArgs(ctx, target, uroot.BuildArgs{
		KernelImage: "ghcr.io/ironcore-dev/core-kernel:0.0.1-kernel-7-1",
		Dir:         filepath.Join("..", "..", ".."),
		UInitcmd:    "booter",
		Packages: []string{
			"github.com/u-root/u-root/cmds/core/init",
			"github.com/u-root/u-root/cmds/core/gosh",
			"./internal/test/booter",
		},
		Platform: ocispec.Platform{Architecture: runtime.GOARCH, OS: "linux"},
	})
	Expect(err).ToNot(HaveOccurred())

	By("tagging the booter")
	Expect(target.Tag(ctx, desc, tag)).To(Succeed())
}

var _ = Describe("Direct Boot", Ordered, func() {
	BeforeAll(func(ctx SpecContext) {
		By("building the booter image")
		BuildBooter(ctx, reg.Repository("booter"), "latest")
	})

	var (
		ns           corev1.Namespace
		systemConfig *redfishsvc.SystemConfig
		serverSpec   *v1alpha1.ServerSpec
		system       *redfishsvc.System
		server       *v1alpha1.Server
	)

	JustBeforeEach(func(ctx SpecContext) {
		By("creating a namespace for testing")
		SetupNamespace(ctx, &ns)

		By("creating a system and server")
		system, server = CreateSystemAndServer(ctx, *systemConfig, *serverSpec)
	})

	BeforeEach(func() {
		systemConfig = new(DefaultSystemConfig())
		SetIPXEScript(systemConfig,
			[]byte(fmt.Sprintf(autoExecIPXEScript,
				hostalias.MustAliasLocalhost(artifactSrvBaseURL.String(), qemu.HostAlias))))
		serverSpec = new(DefaultServerSpec())
		serverSpec.SupportedBootModes = append(serverSpec.SupportedBootModes, v1alpha1.BootModeIPXE)
	})

	DescribeTable("booting",
		func(ctx SpecContext, bootMode v1alpha1.BootMode) {
			By("setting the boot mode of the server")
			Eventually(Update(server, func() {
				server.Spec.BootMode = new(bootMode)
			})).Should(Succeed())

			By("starting a callback server")
			callbackServer := startBootCallbackServer()

			By("creating a server claim")
			claim := &v1alpha1.ServerClaim{
				Namespace:    ns.Name,
				GenerateName: "claim-",
				Spec: v1alpha1.ServerClaimSpec{
					Power: v1alpha1.PowerOn,
					ServerRef: &v1alpha1.LocalObjectReference{
						Name: server.Name,
					},
					Image: reg.Image("booter", "latest"),
					Args:  "reportURL=" + callbackServer.URL(),
				},
			}
			Expect(k8sClient.Create(ctx, claim)).To(Succeed())
			DeferCleanup(DeleteObjectIfExists(claim))

			By("waiting for the claim to be booted")
			Eventually(Object(claim)).WithTimeout(20*time.Second).Should(
				HaveField("Status.Phase", v1alpha1.PhaseBooted), SysDescription(system, "did not boot"))

			By("waiting for the callback to be confirmed")
			Eventually(callbackServer.Booted()).WithTimeout(20*time.Second).
				Should(BeClosed(), SysDescription(system, "did not call boot callback"))

			By("setting the claim's power to powered off")
			Eventually(Update(claim, func() {
				claim.Spec.Power = v1alpha1.PowerOff
			})).Should(Succeed())

			By("waiting for the server to be powered off")
			Eventually(system.Status).WithContext(ctx).Should(HaveField("PowerState", redfishapi.PowerOff))

			By("deleting the claim")
			Expect(k8sClient.Delete(ctx, claim)).To(Succeed())

			By("waiting for the claim to be deleted")
			Eventually(Get(claim)).WithTimeout(20 * time.Second).Should(Satisfy(apierrors.IsNotFound))

			By("asserting the system has been set to EFI shell")
			Expect(system.Status(ctx)).To(HaveField("Boot", SatisfyAll(
				HaveField("OverrideEnabled", redfishapi.ContinuousBootSourceOverrideEnabled),
				HaveField("OverrideTarget", redfishapi.UefiShellBootSource),
			)))
		},
		Entry("ipxe", v1alpha1.BootModeIPXE),
		Entry("iso", v1alpha1.BootModeISO),
		Entry("efi", v1alpha1.BootModeEFI),
	)
})
