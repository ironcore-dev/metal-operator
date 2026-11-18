// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"cmp"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("ServerClaim Scheduler Controller", func() {
	var (
		ns           corev1.Namespace
		server       *metalv1alpha1.Server
		serverState  metalv1alpha1.ServerState
		claimRef     *metalv1alpha1.NamespacedUIDReference
		claim        *metalv1alpha1.ServerClaim
		serverLabels map[string]string
		taints       []metalv1alpha1.Taint
		tolerations  []metalv1alpha1.Toleration
		selector     *metav1.LabelSelector
	)

	JustAfterEach(func() {
		server = nil
		serverState = ""
		claimRef = nil
		claim = nil
		serverLabels = nil
		taints = nil
		tolerations = nil
		selector = nil
	})

	JustBeforeEach(func(ctx SpecContext) {
		By("creating a namespace")
		SetupNamespace(ctx, &ns)

		By("Creating a Server")
		server = &metalv1alpha1.Server{
			GenerateName: "server-",
			Labels:       serverLabels,
			Spec: metalv1alpha1.ServerSpec{
				SystemUUID:     "38947555-7742-3448-3784-823347823834",
				Taints:         taints,
				ServerClaimRef: claimRef,
			},
		}
		Expect(k8sClient.Create(ctx, server)).To(Succeed())
		DeferCleanup(DeleteObject(server))

		By("setting the server to available")
		serverState = cmp.Or(serverState, metalv1alpha1.ServerStateAvailable)
		Eventually(UpdateStatus(server, func() {
			server.Status.State = serverState
		})).Should(Succeed())

		By("creating a server claim")
		claim = &metalv1alpha1.ServerClaim{
			Namespace:    ns.Name,
			GenerateName: "scheduler-",
			Spec: metalv1alpha1.ServerClaimSpec{
				Image:          "foo:bar",
				ServerSelector: selector,
				Tolerations:    tolerations,
			},
		}
		Expect(k8sClient.Create(ctx, claim)).To(Succeed())
		DeferCleanup(DeleteObject(claim))
	})

	When("the server is claimed", func() {
		BeforeEach(func() {
			claimRef = &metalv1alpha1.NamespacedUIDReference{
				Namespace: "other-namespace",
				Name:      "other-claim",
			}
		})

		It("should not schedule the claim", func() {
			Consistently(Object(claim)).Should(HaveField("Spec.ServerRef", BeNil()))
		})
	})

	When("the server is labeled", func() {
		BeforeEach(func(ctx SpecContext) {
			serverLabels = map[string]string{"type": "storage"}
		})

		When("selecting matching labels", func() {
			BeforeEach(func(ctx SpecContext) {
				selector = &metav1.LabelSelector{
					MatchLabels: map[string]string{"type": "storage"},
				}
			})

			It("should schedule the claim", func(ctx SpecContext) {
				Eventually(Object(claim)).Should(
					HaveField("Spec.ServerRef", Equal(&metalv1alpha1.LocalObjectReference{Name: server.Name})),
				)
			})
		})

		When("selecting non-matching labels", func() {
			BeforeEach(func(ctx SpecContext) {
				selector = &metav1.LabelSelector{
					MatchLabels: map[string]string{"type": "compute"},
				}
			})

			It("should not schedule the claim", func(ctx SpecContext) {
				Consistently(Object(claim)).Should(HaveField("Spec.ServerRef", BeNil()))
			})
		})
	})

	When("the server is tainted", func() {
		BeforeEach(func(ctx SpecContext) {
			taints = []metalv1alpha1.Taint{
				{
					Key:    "sanitization-required",
					Value:  "true",
					Effect: metalv1alpha1.TaintEffectNoBind,
				},
			}
		})

		It("should not schedule the claim", func(ctx SpecContext) {
			Consistently(Object(claim)).Should(HaveField("Spec.ServerRef", BeNil()))
		})

		When("tolerating the taints", func() {
			BeforeEach(func() {
				tolerations = []metalv1alpha1.Toleration{
					{
						Key:      "sanitization-required",
						Operator: metalv1alpha1.TolerationOperatorExists,
					},
				}
			})

			It("should schedule the claim", func(ctx SpecContext) {
				Eventually(Object(claim)).Should(HaveField("Spec.ServerRef.Name", server.Name))
			})
		})
	})
})
