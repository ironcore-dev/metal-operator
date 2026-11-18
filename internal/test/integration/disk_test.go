// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	blob2 "github.com/ironcore-dev/ironcore-image/v2/blob"
	uroot "github.com/ironcore-dev/ironcore-image/v2/image/builder/u-root"
	"github.com/ironcore-dev/ironcore-image/v2/image/disk"
	"github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/blob"
	redfishapi "github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
	redfishsvc "github.com/ironcore-dev/metal-operator/internal/test/redfish/service"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	corev1 "k8s.io/api/core/v1"
	"oras.land/oras-go/v2"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

func BuildCirros(ctx SpecContext, target oras.Target, tag string) {
	By("building cirros")
	b, err := blob.DigestedFromFile(intCfg.CirrOSDisk)
	Expect(err).ToNot(HaveOccurred())

	desc, err := disk.BuildWithArgs(ctx, target, disk.BuildArgs{
		Chain:    []blob2.Digested{b},
		Platform: ocispec.Platform{Architecture: runtime.GOARCH, OS: "linux"},
	})
	Expect(err).ToNot(HaveOccurred())

	By("tagging cirros")
	Expect(target.Tag(ctx, desc, tag)).To(Succeed())
}

func BuildBootlet(ctx SpecContext, target oras.Target, tag string) {
	By("building bootlet")
	desc, err := uroot.BuildWithArgs(ctx, target, uroot.BuildArgs{
		KernelImage: "ghcr.io/ironcore-dev/core-kernel:0.0.1-kernel-7-1",
		Dir:         filepath.Join("..", "..", ".."),
		UInitcmd:    "bootlet",
		Packages: []string{
			"github.com/u-root/u-root/cmds/core/init",
			"github.com/u-root/u-root/cmds/core/gosh",
			"./cmd/bootlet",
		},
		Platform: ocispec.Platform{Architecture: runtime.GOARCH, OS: "linux"},
	})
	Expect(err).ToNot(HaveOccurred())

	By("tagging bootlet")
	Expect(target.Tag(ctx, desc, tag)).To(Succeed())
}

const cloudInitTemplate = `#!/bin/sh                                                                                                                                                                
   while ! wget -qO- %s; do sleep 5; done`

var _ = Describe("Disk Boot", Ordered, func() {
	BeforeAll(func(ctx SpecContext) {
		By("building the cirros image")
		BuildCirros(ctx, reg.Repository("cirros"), "latest")

		By("building the bootlet image")
		BuildBootlet(ctx, reg.Repository("bootlet"), "latest")
	})

	var (
		ns     corev1.Namespace
		system *redfishsvc.System
		server *v1alpha1.Server
	)

	BeforeEach(func(ctx SpecContext) {
		By("creating a namespace for testing")
		SetupNamespace(ctx, &ns)

		By("creating a system and a server")
		system, server = CreateSystemAndServer(ctx,
			DefaultSystemConfig(),
			DefaultServerSpec(),
		)
	})

	It("should boot cirros", func(ctx SpecContext) {
		By("starting a callback server")
		callbackServer := startBootCallbackServer()

		By("creating a userdata secret")
		secret := &corev1.Secret{
			Namespace:    ns.Name,
			GenerateName: "userdata-",
			Data: map[string][]byte{
				v1alpha1.DefaultUserDataKey: []byte(fmt.Sprintf(cloudInitTemplate, callbackServer.URL())),
			},
		}
		Expect(k8sClient.Create(ctx, secret)).To(Succeed())
		DeferCleanup(DeleteObject(secret))

		By("creating a server claim")
		claim := &v1alpha1.ServerClaim{
			Namespace:    ns.Name,
			GenerateName: "claim-",
			Spec: v1alpha1.ServerClaimSpec{
				Power: v1alpha1.PowerOn,
				ServerRef: &v1alpha1.LocalObjectReference{
					Name: server.Name,
				},
				Image: reg.Image("cirros", "latest"),
				UserDataRef: &v1alpha1.LocalObjectKeyReference{
					Name: secret.Name,
				},
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())
		DeferCleanup(DeleteObject(claim))

		By("waiting for the claim to be booted")
		Eventually(Object(claim)).
			WithTimeout(40*time.Second).
			Should(HaveField("Status.Phase", v1alpha1.PhaseBooted), SysDescription(system, "Server did not boot in time"))

		By("waiting for the callback to be confirmed")
		Eventually(callbackServer.Booted()).WithTimeout(40*time.Second).Should(BeClosed(), SysDescription(system, "Server did not call back in time"))

		By("setting the claim's power to powered off")
		Eventually(Update(claim, func() {
			claim.Spec.Power = v1alpha1.PowerOff
		})).Should(Succeed())

		By("waiting for the server to be powered off")
		Eventually(system.Status).WithContext(ctx).Should(HaveField("PowerState", redfishapi.PowerOff))
	})
})
