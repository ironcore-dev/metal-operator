// SPDX-FileCopyrightText: 2025 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"fmt"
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
		return &metalv1alpha1.ServerReadinessRule{Name: name, UID: uid}
	}
	keyOf := func(rule *metalv1alpha1.ServerReadinessRule) string {
		key, err := bootstrapCompletedAnnotationKey(rule)
		Expect(err).NotTo(HaveOccurred())
		return key
	}

	It("keys the completion by rule UID whatever the rule name is", func() {
		uid := types.UID("9467b291-4c5e-4f3a-8d1e-0123456789ab")

		for _, name := range []string{"my-rule", strings.Repeat("a", 43), strings.Repeat("a", 120)} {
			key := keyOf(newRule(name, uid))

			Expect(key).To(Equal("readiness.metal.ironcore.dev/uid_" + string(uid)))
			Expect(validation.IsQualifiedName(key)).To(BeEmpty())
		}
	})

	It("gives a recreated rule with the same name a new key", func() {
		Expect(keyOf(newRule("my-rule", "uid-1"))).NotTo(Equal(keyOf(newRule("my-rule", "uid-2"))))
	})

	It("returns an error instead of an invalid key if the UID does not fit", func() {
		Expect(keyOf(newRule("my-rule", types.UID(strings.Repeat("u", 59))))).NotTo(BeEmpty())

		for _, uid := range []types.UID{types.UID(strings.Repeat("u", 60)), types.UID(strings.Repeat("u", 100)), ""} {
			key, err := bootstrapCompletedAnnotationKey(newRule("my-rule", uid))
			Expect(err).To(HaveOccurred())
			Expect(key).To(BeEmpty())
		}
	})

	It("writes the rule name as JSON value", func() {
		Expect(bootstrapCompletedAnnotationValue("my-rule")).To(MatchJSON(`{"rule-name":"my-rule"}`))
	})

	Context("completion annotations", func() {
		reconciler := &ServerReadinessRuleServerReconciler{}

		It("are written by UID with the rule name as value", func() {
			rule := newRule("my-rule", "uid-1")
			server := &metalv1alpha1.Server{}
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, rule)).To(BeFalse())

			modified, err := setBootstrapCompleted(server, rule)
			Expect(err).NotTo(HaveOccurred())
			Expect(modified).To(BeTrue())
			Expect(server.Annotations).To(HaveLen(1))
			Expect(server.Annotations).To(HaveKeyWithValue(keyOf(rule), MatchJSON(`{"rule-name":"my-rule"}`)))

			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, rule)).To(BeTrue())
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, newRule("my-rule", "uid-2"))).To(BeFalse())
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, newRule("other-rule", "uid-3"))).To(BeFalse())
		})

		It("are still read from the legacy name based key with the value true", func() {
			server := &metalv1alpha1.Server{
				Annotations: map[string]string{legacyBootstrapCompletedAnnotationPrefix + "my-rule": "true"},
			}

			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, newRule("my-rule", "uid-1"))).To(BeTrue())
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, newRule("other-rule", "uid-2"))).To(BeFalse())
		})

		It("migrate the legacy annotation of the rule to the UID based one", func() {
			rule := newRule("my-rule", "uid-1")
			otherLegacyKey := legacyBootstrapCompletedAnnotationPrefix + "other-rule"
			server := &metalv1alpha1.Server{Annotations: map[string]string{
				legacyBootstrapCompletedAnnotationPrefix + "my-rule": "true",
				otherLegacyKey: "true",
			}}

			modified, err := migrateLegacyBootstrapCompleted(server, rule)
			Expect(err).NotTo(HaveOccurred())
			Expect(modified).To(BeTrue())
			Expect(server.Annotations).To(HaveLen(2))
			Expect(server.Annotations).To(HaveKeyWithValue(keyOf(rule), MatchJSON(`{"rule-name":"my-rule"}`)))
			Expect(server.Annotations).To(HaveKeyWithValue(otherLegacyKey, "true"))
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, rule)).To(BeTrue())

			modified, err = migrateLegacyBootstrapCompleted(server, rule)
			Expect(err).NotTo(HaveOccurred())
			Expect(modified).To(BeFalse())
		})

		It("migrate by removing a legacy annotation next to an existing UID based one", func() {
			rule := newRule("my-rule", "uid-1")
			server := &metalv1alpha1.Server{Annotations: map[string]string{
				legacyBootstrapCompletedAnnotationPrefix + "my-rule": "true",
				keyOf(rule): "existing",
			}}

			modified, err := migrateLegacyBootstrapCompleted(server, rule)
			Expect(err).NotTo(HaveOccurred())
			Expect(modified).To(BeTrue())
			Expect(server.Annotations).To(Equal(map[string]string{keyOf(rule): "existing"}))
		})

		It("keep the legacy annotation if the UID based one cannot be written", func() {
			rule := newRule("my-rule", "")
			server := &metalv1alpha1.Server{
				Annotations: map[string]string{legacyBootstrapCompletedAnnotationPrefix + "my-rule": "true"},
			}

			modified, err := migrateLegacyBootstrapCompleted(server, rule)
			Expect(err).To(HaveOccurred())
			Expect(modified).To(BeFalse())
			Expect(server.Annotations).To(HaveKeyWithValue(legacyBootstrapCompletedAnnotationPrefix+"my-rule", "true"))
			Expect(reconciler.isServerReadinessRuleBootstrapCompleted(server, rule)).To(BeTrue())
		})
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
				HaveField("Annotations", HaveKeyWithValue(completedKey, MatchJSON(fmt.Sprintf(`{"rule-name":%q}`, rule.Name)))),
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

		It("should migrate the legacy completion annotation to the UID based one", func(ctx SpecContext) {
			By("creating a rule that matches the server")
			rule := &metalv1alpha1.ServerReadinessRule{
				GenerateName: "legacy-rule-",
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
							"legacy": "annotation",
						},
					},
				},
			}
			Expect(k8sClient.Create(ctx, rule)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, rule)
			completedKey, err := bootstrapCompletedAnnotationKey(rule)
			Expect(err).NotTo(HaveOccurred())
			legacyKey := legacyBootstrapCompletedAnnotationKey(rule.Name)

			By("creating a server that has the legacy completion annotation")
			server := &metalv1alpha1.Server{
				GenerateName: "server-",
				Labels: map[string]string{
					"legacy": "annotation",
				},
				Annotations: map[string]string{
					legacyKey: "true",
				},
			}
			Expect(k8sClient.Create(ctx, server)).Should(Succeed())
			DeferCleanup(k8sClient.Delete, server)

			By("waiting for the legacy annotation to be replaced by the UID based one")
			Eventually(Object(server)).Should(SatisfyAll(
				HaveField("Annotations", HaveKeyWithValue(completedKey, MatchJSON(fmt.Sprintf(`{"rule-name":%q}`, rule.Name)))),
				HaveField("Annotations", Not(HaveKey(legacyKey))),
			))

			By("asserting the completed rule does not taint the server")
			Consistently(Object(server)).Should(HaveField("Spec.Taints", BeEmpty()))
		})
	})
})
