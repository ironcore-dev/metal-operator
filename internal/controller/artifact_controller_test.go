// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	artifactpkg "github.com/ironcore-dev/metal-operator/internal/artifact"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gstruct"
	"github.com/opencontainers/go-digest"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
)

var _ = Describe("Artifact Controller", func() {
	var ns *corev1.Namespace

	BeforeEach(func(ctx SpecContext) {
		ns = &corev1.Namespace{
			GenerateName: "artifact-test-",
		}
		Expect(k8sClient.Create(ctx, ns)).To(Succeed())
		DeferCleanup(func(ctx SpecContext) error {
			return k8sClient.Delete(ctx, ns)
		})
	})

	It("should reconcile an artifact", func(ctx SpecContext) {
		By("creating an artifact")
		artifact := &metalv1alpha1.Artifact{
			Namespace:    ns.Name,
			GenerateName: "artifact-test-",
			Spec: metalv1alpha1.ArtifactSpec{
				Builder: artifactpkg.ISOBuilderName,
				Config: metalv1alpha1.ArtifactConfig{
					Direct: &metalv1alpha1.DirectArtifactConfig{
						ImageRef:  "my-image",
						Cmdline:   "my-cmdline",
						Args:      "my-args",
						OSRelease: "my-os-release",
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, artifact)).To(Succeed())

		By("waiting for the artifact to report as ready")
		Eventually(Object(artifact)).Should(
			HaveField("Status.Conditions",
				ContainElement(gstruct.MatchFields(gstruct.IgnoreExtras, gstruct.Fields{
					"Type":   Equal(metalv1alpha1.ArtifactAvailable),
					"Status": Equal(metav1.ConditionTrue),
				}))))

		By("getting the created bundle")
		bundle, err := artifactpkg.SelectBundle(ctx, k8sClient, artifact)
		Expect(err).NotTo(HaveOccurred())

		By("inspecting the created bundle")
		Expect(bundle.Entry).To(Equal("boot.iso"))
		Expect(bundle.Files).To(ConsistOf(metalv1alpha1.BundleFile{
			Path:        "boot.iso",
			Digest:      digest.FromBytes([]byte("iso")),
			ContentType: "application/vnd.efi-iso",
			Size:        int64(len("iso")),
		}))
	})
})
