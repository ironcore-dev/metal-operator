// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("Server Controller", func() {
	var ns corev1.Namespace
	BeforeEach(func(ctx SpecContext) {
		SetupNamespace(ctx, &ns)
	})

	It("should transition a server to released state and back to available", func(ctx SpecContext) {
		By("creating a server")
		server := &metalv1alpha1.Server{
			GenerateName: "server-",
			Spec: metalv1alpha1.ServerSpec{
				SystemUUID:    "38947555-7742-3448-3784-823347823834",
				ReclaimPolicy: metalv1alpha1.ServerReclaimPolicyRetain,
			},
		}
		Expect(k8sClient.Create(ctx, server)).To(Succeed())
		DeferCleanup(DeleteObject(server))

		By("publishing system information")
		logicalCPUs := 128
		memoryBytes := int64(512 << 30)
		storageBytes := int64(2 << 40)
		fakeSystemInspector.SetSystemInfo(server.Name, boot.SystemInfo{
			LogicalCPUs:  &logicalCPUs,
			MemoryBytes:  &memoryBytes,
			StorageBytes: &storageBytes,
			Manufacturer: "Test Manufacturer",
			Model:        "Test Model",
			SKU:          "Test SKU",
			SerialNumber: "Test Serial Number",
			BIOSVersion:  "1.2.3",
		})

		By("creating a server claim")
		claim := &metalv1alpha1.ServerClaim{
			Name:      "test-claim",
			Namespace: ns.Name,
			Spec: metalv1alpha1.ServerClaimSpec{
				ServerRef: &metalv1alpha1.LocalObjectReference{
					Name: server.Name,
				},
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())
		DeferCleanup(DeleteObjectIfExists(claim))

		By("waiting for the server to be reserved")
		claimRef := metalv1alpha1.NamespacedUIDReference{
			Namespace: claim.Namespace,
			Name:      claim.Name,
			UID:       claim.UID,
		}
		Eventually(Object(server)).To(SatisfyAll(
			HaveField("Spec.ServerClaimRef", Equal(&claimRef)),
			HaveField("Status.State", metalv1alpha1.ServerStateBound),
			HaveField("Status.Info", Equal(metalv1alpha1.ServerInfo{
				Manufacturer: "Test Manufacturer",
				Model:        "Test Model",
				SKU:          "Test SKU",
				SerialNumber: "Test Serial Number",
				BIOSVersion:  "1.2.3",
			})),
			HaveField("Status.Capacity", Equal(metalv1alpha1.ResourceList{
				metalv1alpha1.ResourceCPU:     resource.MustParse("128"),
				metalv1alpha1.ResourceMemory:  resource.MustParse("512Gi"),
				metalv1alpha1.ResourceStorage: resource.MustParse("2Ti"),
			})),
		))

		By("deleting the server claim")
		Expect(k8sClient.Delete(ctx, claim)).To(Succeed())

		By("waiting for the server claim to be gone")
		Eventually(Get(claim)).To(Satisfy(apierrors.IsNotFound))

		By("waiting for the server be released")
		Eventually(Object(server)).To(SatisfyAll(
			HaveField("Spec.ServerClaimRef", &claimRef),
			HaveField("Status.State", metalv1alpha1.ServerStateReleased),
		))

		By("deleting the claim ref of the server")
		Eventually(Update(server, func() {
			server.Spec.ServerClaimRef = nil
		})).To(Succeed())

		By("waiting for the server to be available again")
		Eventually(Object(server)).To(HaveField("Status.State", metalv1alpha1.ServerStateAvailable))
	})

	It("should allow pre-binding of server claims", func(ctx SpecContext) {
		By("creating a server bound to the claim")
		server := &metalv1alpha1.Server{
			GenerateName: "server-",
			Spec: metalv1alpha1.ServerSpec{
				SystemUUID: "47947555-7742-3448-3784-823347823835",
				ServerClaimRef: &metalv1alpha1.NamespacedUIDReference{
					Namespace: ns.Name,
					Name:      "pre-bound",
				},
				ReclaimPolicy: metalv1alpha1.ServerReclaimPolicyRetain,
			},
		}
		Expect(k8sClient.Create(ctx, server)).To(Succeed())
		DeferCleanup(DeleteObject(server))

		By("creating a claim")
		claim := &metalv1alpha1.ServerClaim{
			Namespace: ns.Name,
			Name:      "pre-bound",
			Spec: metalv1alpha1.ServerClaimSpec{
				Power: metalv1alpha1.PowerOn,
				ServerRef: &metalv1alpha1.LocalObjectReference{
					Name: server.Name,
				},
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())
		DeferCleanup(DeleteObject(claim))

		By("waiting for the server to be reserved without going through discovery")
		Eventually(Object(server)).Should(SatisfyAll(
			beBoundToClaim(claim),
			HaveField("Status.State", metalv1alpha1.ServerStateBound),
		))
		Consistently(Object(server)).Should(SatisfyAll(
			beBoundToClaim(claim),
			HaveField("Status.State", metalv1alpha1.ServerStateBound),
		))
	})

	Context("Parked state", func() {
		requestOperation := func(server *metalv1alpha1.Server, operation string) func() error {
			return Update(server, func() {
				metav1.SetMetaDataAnnotation(&server.ObjectMeta, metalv1alpha1.OperationAnnotation, operation)
			})
		}

		It("should park a free server and resume to available", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Spec: metalv1alpha1.ServerSpec{
					SystemUUID: "38947555-7742-3448-3784-823347823834",
				},
			}
			Expect(k8sClient.Create(ctx, server)).To(Succeed())
			DeferCleanup(DeleteObject(server))

			By("parking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationPark)).Should(Succeed())

			By("waiting for the server to be parked")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Status.State", metalv1alpha1.ServerStateParked),
				HaveField("Annotations", SatisfyAll(
					HaveKeyWithValue(metalv1alpha1.ParkedAnnotation, Not(BeEmpty())),
					Not(HaveKey(metalv1alpha1.OperationAnnotation)),
				)),
			))
			Eventually(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOff))

			By("unparking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationUnpark)).Should(Succeed())

			By("Ensuring the server resumes to available and the unpark request is consumed")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Status.State", metalv1alpha1.ServerStateAvailable),
				HaveField("Annotations", Not(HaveKey(metalv1alpha1.OperationAnnotation))),
			))
		})

		It("should park a claimed server, keep the claim bound, and resume to bound", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Spec: metalv1alpha1.ServerSpec{
					SystemUUID: "38947555-7742-3448-3784-823347823834",
				},
			}
			Expect(k8sClient.Create(ctx, server)).To(Succeed())
			DeferCleanup(DeleteObject(server))

			By("creating a claim")
			claim := &metalv1alpha1.ServerClaim{
				Name:      "parked-claim",
				Namespace: ns.Name,
				Spec: metalv1alpha1.ServerClaimSpec{
					ServerRef: &metalv1alpha1.LocalObjectReference{Name: server.Name},
				},
			}
			Expect(k8sClient.Create(ctx, claim)).To(Succeed())
			DeferCleanup(DeleteObject(claim))

			By("waiting for the server to be bound to the claim")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Status.State", metalv1alpha1.ServerStateBound),
				beBoundToClaim(claim),
			))

			By("parking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationPark)).Should(Succeed())

			By("waiting for the server to be parked")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Status.State", metalv1alpha1.ServerStateParked),
				beBoundToClaim(claim),
			))

			By("Requesting unpark to resume")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationUnpark)).Should(Succeed())

			By("Ensuring the server resumes to reserved")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Status.State", metalv1alpha1.ServerStateBound),
				beBoundToClaim(claim),
			))
		})

		It("should not deadlock on deletion while parked", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Spec: metalv1alpha1.ServerSpec{
					SystemUUID: "38947555-7742-3448-3784-823347823834",
				},
			}
			Expect(k8sClient.Create(ctx, server)).To(Succeed())
			DeferCleanup(DeleteObjectIfExists(server))

			By("parking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationPark)).Should(Succeed())

			By("waiting for the server to be parked")
			Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateParked))

			By("Deleting the parked server")
			Expect(k8sClient.Delete(ctx, server)).To(Succeed())

			By("Ensuring the server is gone (finalizer removed despite being parked)")
			Eventually(Get(server)).Should(Satisfy(apierrors.IsNotFound))
		})

		It("should not power off a parked server that the external actor powered on", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Spec: metalv1alpha1.ServerSpec{
					SystemUUID: "38947555-7742-3448-3784-823347823834",
				},
			}
			Expect(k8sClient.Create(ctx, server)).To(Succeed())
			DeferCleanup(DeleteObject(server))

			By("parking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationPark)).Should(Succeed())

			By("waiting for the server to be parked")
			Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateParked))

			By("modifying the power control of that server")
			fakePowerControl.SetPowerState(server.Name, boot.PowerStateOn)

			By("asserting the power control does not get modified")
			Consistently(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOn))

			By("nudging a reconciliation while parked (dummy annotation)")
			Eventually(Update(server, func() {
				metav1.SetMetaDataAnnotation(&server.ObjectMeta, "metal.ironcore.dev/parked-tickle", "true")
			})).Should(Succeed())

			By("Ensuring the operator does not power the parked server back off")
			Consistently(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOn))

			By("Resuming the server via an unpark request")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationUnpark)).Should(Succeed())
			Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateAvailable))
		})

		It("should reset servers when requested", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Spec: metalv1alpha1.ServerSpec{
					SystemUUID: "38947555-7742-3448-3784-823347823834",
				},
			}
			Expect(k8sClient.Create(ctx, server)).To(Succeed())
			DeferCleanup(DeleteObject(server))

			By("parking the server")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationPark)).Should(Succeed())

			By("waiting for the server to report as parked")
			Eventually(Object(server)).Should(HaveField("Status.State", metalv1alpha1.ServerStateParked))

			By("requesting a reset operation")
			Eventually(requestOperation(server, metalv1alpha1.OperationAnnotationReboot)).Should(Succeed())

			By("waiting for the power control to report the reboot")
			Eventually(fakePowerControl.PowerStateOf(server.Name)).Should(Equal(boot.PowerStateOn))
		})
	})
})

func beBoundToClaim(claim *metalv1alpha1.ServerClaim) types.GomegaMatcher {
	return HaveField("Spec.ServerClaimRef", Equal(&metalv1alpha1.NamespacedUIDReference{
		Namespace: claim.Namespace,
		Name:      claim.Name,
		UID:       claim.UID,
	}))
}
