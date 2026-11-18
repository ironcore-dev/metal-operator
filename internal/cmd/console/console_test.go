// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package console

import (
	"context"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
)

var _ = Describe("Console Access", func() {
	ns := SetupTest()

	AfterEach(func(ctx context.Context) {
		By("Deleting the Server, BMC and BMCSecret resources")
		Expect(k8sClient.DeleteAllOf(ctx, &metalv1alpha1.Server{})).To(Succeed())
	})

	It("should successfully construct console config for Server with inline configuration", func(ctx SpecContext) {
		By("Creating a BMCSecret")
		bmcSecret := &corev1.Secret{
			Namespace:    ns.Name,
			GenerateName: "test-", Data: map[string][]byte{
				"username": []byte("foo"),
				"password": []byte("bar"),
			},
		}
		Expect(k8sClient.Create(ctx, bmcSecret)).To(Succeed())

		By("Creating a Server object")
		server := &metalv1alpha1.Server{
			GenerateName: "test-",
			Spec: metalv1alpha1.ServerSpec{
				SystemUUID: "38947555-7742-3448-3784-823347823834",
				BMC: &metalv1alpha1.BMCAccess{
					Redfish: &metalv1alpha1.BMCRedfish{
						Address: "http://10.0.0.1",
						CredentialsRef: &metalv1alpha1.ObjectReference{
							Namespace: ns.Name,
							Name:      bmcSecret.Name,
						},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, server)).To(Succeed())

		config, err := GetConfigForServerName(ctx, k8sClient, server.Name)
		Expect(err).NotTo(HaveOccurred())
		Expect(config).To(Equal(&Config{
			BMCHost:  "10.0.0.1",
			Username: "foo",
			Password: "bar",
		}))
	})
})
