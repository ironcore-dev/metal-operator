// SPDX-FileCopyrightText: 2025 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"strings"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("bootstrapCompletedAnnotationKey", func() {
	newRule := func(name string, uid types.UID) *metalv1alpha1.ServerReadinessRule {
		return &metalv1alpha1.ServerReadinessRule{ObjectMeta: metav1.ObjectMeta{Name: name, UID: uid}}
	}
	keyOf := func(rule *metalv1alpha1.ServerReadinessRule) string {
		key, err := bootstrapCompletedAnnotationKey(rule)
		Expect(err).NotTo(HaveOccurred())
		return key
	}

	It("keeps the legacy name based key for rule names that fit the annotation limit", func() {
		Expect(keyOf(newRule("my-rule", "uid-1"))).To(Equal("readiness.metal.ironcore.dev/bootstrap-completed-my-rule"))
		maxName := strings.Repeat("a", 43)
		Expect(keyOf(newRule(maxName, "uid-1"))).To(Equal(serverReadinessRuleBootstrapCompletedAnnotationPrefix + maxName))
	})

	It("keys longer rule names by UID with a key that is valid and cannot collide with a rule name key", func() {
		uid := types.UID("9467b291-4c5e-4f3a-8d1e-0123456789ab")
		key := keyOf(newRule(strings.Repeat("a", 44), uid))

		Expect(key).To(Equal("readiness.metal.ironcore.dev/uid_" + string(uid)))
		Expect(validation.IsQualifiedName(key)).To(BeEmpty())
		Expect(key).NotTo(HavePrefix(serverReadinessRuleBootstrapCompletedAnnotationPrefix))
	})

	It("gives a recreated rule with a longer name a new key", func() {
		name := strings.Repeat("a", 44)
		Expect(keyOf(newRule(name, "uid-1"))).NotTo(Equal(keyOf(newRule(name, "uid-2"))))
	})

	It("returns an error instead of an invalid key if the UID does not fit", func() {
		name := strings.Repeat("a", 44)
		Expect(keyOf(newRule(name, types.UID(strings.Repeat("u", 59))))).NotTo(BeEmpty())

		for _, uid := range []types.UID{types.UID(strings.Repeat("u", 60)), types.UID(strings.Repeat("u", 100)), ""} {
			key, err := bootstrapCompletedAnnotationKey(newRule(name, uid))
			Expect(err).To(HaveOccurred())
			Expect(key).To(BeEmpty())
		}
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
		DescribeTable("should add and remove the taint then the server matches", func(ctx SpecContext, ruleGenerateName string) {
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
				GenerateName: ruleGenerateName,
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
			completedKey, err := bootstrapCompletedAnnotationKey(rule)
			Expect(err).NotTo(HaveOccurred())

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
				HaveField("Annotations", HaveKeyWithValue(completedKey, "true")),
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
		},
			Entry("with a rule name that fits the annotation limit", "rule-"),
			Entry("with a rule name longer than the annotation limit", strings.Repeat("r", 44)+"-"),
		)
	})
})
