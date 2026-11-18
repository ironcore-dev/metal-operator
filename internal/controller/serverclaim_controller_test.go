// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	imagetesting "github.com/ironcore-dev/metal-operator/internal/image/testing"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("ServerClaim Controller", func() {
	var (
		ns     corev1.Namespace
		server *metalv1alpha1.Server
	)

	BeforeEach(func(ctx SpecContext) {
		By("setting up a namespace")
		SetupNamespace(ctx, &ns)

		By("Creating a Server")
		server = &metalv1alpha1.Server{
			GenerateName: "server-",
			Spec: metalv1alpha1.ServerSpec{
				SystemUUID:   "38947555-7742-3448-3784-823347823834",
				Architecture: "amd64",
			},
		}
		Expect(k8sClient.Create(ctx, server)).To(Succeed())
		DeferCleanup(DeleteObject(server))

		Eventually(UpdateStatus(server, func() {
			server.Status.State = metalv1alpha1.ServerStateAvailable
		})).Should(Succeed())
	})

	It("should successfully claim a server in available state", func(ctx SpecContext) {
		By("creating a userdata secret")
		userdataSecret := &corev1.Secret{
			Namespace:    ns.Name,
			GenerateName: "userdata-",
			Data: map[string][]byte{
				metalv1alpha1.DefaultUserDataKey: []byte("bar"),
			},
		}
		Expect(k8sClient.Create(ctx, userdataSecret)).To(Succeed())
		DeferCleanup(DeleteObject(userdataSecret))

		fakeRepoProvider.AddRepository("foo", "bar")
		fakeImageResolver.AddImage("foo/bar", "amd64", metalv1alpha1.ImageKindDirect)

		By("creating a server claim")
		claim := &metalv1alpha1.ServerClaim{
			Namespace:    ns.Name,
			GenerateName: "claim-",
			Spec: metalv1alpha1.ServerClaimSpec{
				Power:       metalv1alpha1.PowerOn,
				ServerRef:   &metalv1alpha1.LocalObjectReference{Name: server.Name},
				UserDataRef: &metalv1alpha1.LocalObjectKeyReference{Name: userdataSecret.Name},
				Cmdline:     "cmdline",
				Args:        "args",
				Image:       "foo/bar",
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())
		DeferCleanup(DeleteObjectIfExists(claim))

		By("verifying the created direct deployment")
		Eventually(fakeDirectDeployer.DeploymentOf(server.Name)).Should(SatisfyAll(
			HaveField("Config", deploy.DirectConfig{
				Metadata: boot.ServerClaimMetadata{
					Namespace: claim.Namespace,
					Name:      claim.Name,
					UID:       claim.UID,
				},
				ImageRef: imagetesting.FormatFakeImageRef("foo/bar", "amd64", metalv1alpha1.ImageKindDirect),
				UserData: []byte("bar"),
				Hostname: claim.Name,
				Cmdline:  "cmdline",
				Args:     "args",
			}),
		))

		By("verifying the power state")
		Eventually(fakePowerControl.PowerStateOf(server.Name)).To(Equal(boot.PowerStateOn))

		Eventually(Object(claim)).Should(HaveField("Status.Phase", Equal(metalv1alpha1.PhaseBooted)))

		By("Deleting the ServerClaim")
		Expect(k8sClient.Delete(ctx, claim)).To(Succeed())

		By("Ensuring that the ServerClaim is deleted")
		Eventually(Get(claim)).Should(Satisfy(apierrors.IsNotFound))

		By("Ensuring that the Server is available")
		Eventually(Object(server)).Should(SatisfyAll(
			HaveField("Spec.ServerClaimRef", BeNil()),
			HaveField("Status.State", metalv1alpha1.ServerStateAvailable),
		))
	})

	It("should allow deletion of ServerClaim without a Server", func(ctx SpecContext) {
		fakeRepoProvider.AddRepository("foo", "bar")
		fakeImageResolver.AddImage("foo/bar", "amd64", metalv1alpha1.ImageKindDirect)

		By("Creating a ServerClaim")
		claim := &metalv1alpha1.ServerClaim{
			Namespace:    ns.Name,
			GenerateName: "test-",
			Spec: metalv1alpha1.ServerClaimSpec{
				Power:     metalv1alpha1.PowerOn,
				ServerRef: &metalv1alpha1.LocalObjectReference{Name: "non-existent-server"},
				Image:     "foo/bar",
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())

		By("Deleting the ServerClaim")
		Expect(k8sClient.Delete(ctx, claim)).To(Succeed())

		By("Ensuring that the ServerClaim is deleted")
		Eventually(Get(claim)).Should(Satisfy(apierrors.IsNotFound))
	})

	It("should stand down and not revert power while the bound server is parked", func(ctx SpecContext) {
		fakeRepoProvider.AddRepository("foo", "bar")
		fakeImageResolver.AddImage("foo/bar", "amd64", metalv1alpha1.ImageKindDirect)

		By("Creating a ServerClaim with PowerOn")
		claim := &metalv1alpha1.ServerClaim{
			Namespace: ns.Name,
			Name:      "parked-stand-down-claim",
			Spec: metalv1alpha1.ServerClaimSpec{
				Power:     metalv1alpha1.PowerOn,
				ServerRef: &metalv1alpha1.LocalObjectReference{Name: server.Name},
				Image:     "foo/bar",
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())

		By("Ensuring the server is reserved and the claim is bound")
		Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateBound))

		By("Parking the server")
		Eventually(Update(server, func() {
			metav1.SetMetaDataAnnotation(&server.ObjectMeta, metalv1alpha1.OperationAnnotation, metalv1alpha1.OperationAnnotationPark)
		})).Should(Succeed())
		Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateParked))

		By("Ensuring the server is powered off while parked")
		Eventually(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOff))

		By("Resuming the server via an unpark request")
		Eventually(Update(server, func() {
			metav1.SetMetaDataAnnotation(&server.ObjectMeta, metalv1alpha1.OperationAnnotation, metalv1alpha1.OperationAnnotationUnpark)
		})).Should(Succeed())

		By("Ensuring the server resumes to reserved and the state machine re-applies power")
		Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateBound))
		Eventually(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOn))

		By("Removing the ServerClaim")
		Expect(k8sClient.Delete(ctx, claim)).To(Succeed())
		Eventually(Get(claim)).To(Satisfy(apierrors.IsNotFound))
	})
})
