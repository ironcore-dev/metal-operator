// SPDX-FileCopyrightText: 2025 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("bootstrapCompletedAnnotationKey", func() {
	It("keeps the legacy key for short rule names", func() {
		Expect(bootstrapCompletedAnnotationKey("my-rule")).To(Equal("readiness.metal.ironcore.dev/bootstrap-completed-my-rule"))
		maxName := strings.Repeat("a", 43)
		Expect(bootstrapCompletedAnnotationKey(maxName)).To(Equal(serverReadinessRuleBootstrapCompletedAnnotationPrefix + maxName))
	})

	It("produces a valid, deterministic and unique key for long rule names", func() {
		longA := "metal-settings-hpe-proliant-dl380-gen11-cc-ironcore-9467b291"
		longB := "metal-settings-hpe-proliant-dl380-gen11-cc-ironcore-9467b292"
		keyA := bootstrapCompletedAnnotationKey(longA)

		Expect(validation.IsQualifiedName(keyA)).To(BeEmpty())
		Expect(bootstrapCompletedAnnotationKey(longA)).To(Equal(keyA))
		Expect(bootstrapCompletedAnnotationKey(longB)).NotTo(Equal(keyA))
	})

	It("does not collide a long rule name with a short rule name equal to its former hashed key", func() {
		longName := strings.Repeat("a", 60)
		sum := sha256.Sum256([]byte(longName))
		shortName := strings.Repeat("a", 34) + "-" + hex.EncodeToString(sum[:])[:bootstrapCompletedHashLength]
		Expect(validation.IsDNS1123Subdomain(shortName)).To(BeEmpty())

		shortKey := bootstrapCompletedAnnotationKey(shortName)
		longKey := bootstrapCompletedAnnotationKey(longName)

		Expect(shortKey).To(Equal(serverReadinessRuleBootstrapCompletedAnnotationPrefix + shortName))
		Expect(longKey).NotTo(Equal(shortKey))
		Expect(validation.IsQualifiedName(longKey)).To(BeEmpty())
		Expect(strings.TrimPrefix(longKey, serverReadinessRuleBootstrapCompletedAnnotationPrefix)).To(HaveLen(maxAnnotationNameLength - bootstrapCompletedNamePrefixLength))
	})

	It("does not end the truncated part with a separator", func() {
		name := strings.Repeat("a", 33) + "-" + strings.Repeat("b", 30)
		Expect(validation.IsQualifiedName(bootstrapCompletedAnnotationKey(name))).To(BeEmpty())
	})
})

var _ = Describe("ServerReadinessRuleServer Controller", func() {
	SetupTest(nil)

	Context("Continuous Mode", func() {
		It("should add and remove the taint then the server matches", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Labels: map[string]string{
					"foo": "bar",
				},
			}
			Expect(k8sClient.Create(ctx, server)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, server)

			By("creating a server readiness rule")
			rule := &metalv1alpha1.ServerReadinessRule{
				GenerateName: "rule-",
				Spec: metalv1alpha1.ServerReadinessRuleSpec{
					Conditions: []metalv1alpha1.ConditionRequirement{
						{
							Type:           "CustomType",
							RequiredStatus: metav1.ConditionTrue,
						},
					},
					EnforcementMode: metalv1alpha1.EnforcementModeContinuous,
					Taint: metalv1alpha1.Taint{
						Key:    "SomeTaint",
						Value:  "SomeValue",
						Effect: metalv1alpha1.TaintEffectNoBind,
					},
					ServerSelector: metav1.LabelSelector{
						MatchLabels: map[string]string{
							"foo": "bar",
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, rule)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, rule)

			By("waiting for the server to be tainted as it does not have the condition")
			Eventually(Object(server)).Should(HaveField("Spec.Taints", Equal([]metalv1alpha1.Taint{
				{Key: "SomeTaint", Value: "SomeValue", Effect: metalv1alpha1.TaintEffectNoBind},
			})))

			By("setting the condition")
			Eventually(UpdateStatus(server, func() {
				server.Status.Conditions = append(server.Status.Conditions, metav1.Condition{
					Type:               "CustomType",
					Status:             metav1.ConditionTrue,
					Reason:             "CustomReason",
					Message:            "CustomMessage",
					LastTransitionTime: metav1.Now(),
				})
			})).Should(Succeed())

			By("waiting for the server to loose the taint")
			Eventually(Object(server)).Should(HaveField("Spec.Taints", BeEmpty()))

			By("setting the condition to false")
			Eventually(UpdateStatus(server, func() {
				server.Status.Conditions = append(server.Status.Conditions, metav1.Condition{
					Type:               "CustomType",
					Status:             metav1.ConditionFalse,
					Reason:             "CustomReason",
					Message:            "CustomMessage",
					LastTransitionTime: metav1.Now(),
				})
			})).Should(Succeed())

			By("waiting for the server to be tainted again")
			Eventually(Object(server)).Should(HaveField("Spec.Taints", Equal([]metalv1alpha1.Taint{
				{Key: "SomeTaint", Value: "SomeValue", Effect: metalv1alpha1.TaintEffectNoBind},
			})))
		})
	})

	Context("BootstrapOnly Mode", func() {
		It("should add and remove the taint then the server matches", func(ctx SpecContext) {
			By("creating a server")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Labels: map[string]string{
					"foo": "bar",
				},
			}
			Expect(k8sClient.Create(ctx, server)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, server)

			By("creating a server readiness rule")
			rule := &metalv1alpha1.ServerReadinessRule{
				GenerateName: "rule-",
				Spec: metalv1alpha1.ServerReadinessRuleSpec{
					Conditions: []metalv1alpha1.ConditionRequirement{
						{
							Type:           "CustomType",
							RequiredStatus: metav1.ConditionTrue,
						},
					},
					EnforcementMode: metalv1alpha1.EnforcementModeBootstrapOnly,
					Taint: metalv1alpha1.Taint{
						Key:    "SomeTaint",
						Value:  "SomeValue",
						Effect: metalv1alpha1.TaintEffectNoBind,
					},
					ServerSelector: metav1.LabelSelector{
						MatchLabels: map[string]string{
							"foo": "bar",
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, rule)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, rule)

			By("waiting for the server to be tainted as it does not have the condition")
			Eventually(Object(server)).Should(HaveField("Spec.Taints", Equal([]metalv1alpha1.Taint{
				{Key: "SomeTaint", Value: "SomeValue", Effect: metalv1alpha1.TaintEffectNoBind},
			})))

			By("setting the condition")
			Eventually(UpdateStatus(server, func() {
				server.Status.Conditions = append(server.Status.Conditions, metav1.Condition{
					Type:               "CustomType",
					Status:             metav1.ConditionTrue,
					Reason:             "CustomReason",
					Message:            "CustomMessage",
					LastTransitionTime: metav1.Now(),
				})
			})).Should(Succeed())

			By("waiting for the server to loose the taint and have the annotation")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Annotations", HaveKeyWithValue(bootstrapCompletedAnnotationKey(rule.Name), "true")),
				HaveField("Spec.Taints", BeEmpty()),
			))

			By("setting the condition to false")
			Eventually(UpdateStatus(server, func() {
				server.Status.Conditions = append(server.Status.Conditions, metav1.Condition{
					Type:               "CustomType",
					Status:             metav1.ConditionFalse,
					Reason:             "CustomReason",
					Message:            "CustomMessage",
					LastTransitionTime: metav1.Now(),
				})
			})).Should(Succeed())

			By("asserting the server does not get tainted again")
			Consistently(Object(server)).Should(HaveField("Spec.Taints", BeEmpty()))
		})
	})
})
