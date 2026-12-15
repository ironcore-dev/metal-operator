// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"

	"github.com/stmcginnis/gofish"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/ironcore-dev/metal-operator/bmc/mock/server"
)

const testSystemURI = "/redfish/v1/Systems/437XR1138R2"

var _ = Describe("SecureBoot", func() {
	var (
		ms     *server.MockServer
		bmc    *RedfishBaseBMC
		cancel context.CancelFunc
		srvURL string
	)

	const dbBase = "/redfish/v1/Systems/437XR1138R2/SecureBoot/SecureBootDatabases/"

	// getJSON GETs a Redfish resource straight from the mock server.
	getJSON := func(resourcePath string) map[string]any {
		GinkgoHelper()
		resp, err := http.Get(srvURL + resourcePath)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		var out map[string]any
		Expect(json.NewDecoder(resp.Body).Decode(&out)).To(Succeed())
		return out
	}

	// members returns the @odata.id of every member of a collection.
	members := func(collectionPath string) []string {
		GinkgoHelper()
		var ids []string
		raw, _ := getJSON(collectionPath)["Members"].([]any)
		for _, m := range raw {
			if mm, ok := m.(map[string]any); ok {
				id, _ := mm["@odata.id"].(string)
				ids = append(ids, id)
			}
		}
		return ids
	}

	// expectEnrolled runs enroll and asserts that exactly one new member whose
	// field equals want appears in target, and that no collection in untouched changes.
	expectEnrolled := func(enroll func(), target, field, want string, untouched ...string) {
		GinkgoHelper()
		before := members(target)
		untouchedBefore := make([][]string, len(untouched))
		for i, u := range untouched {
			untouchedBefore[i] = members(u)
		}

		enroll()

		var added []string
		for _, id := range members(target) {
			if !slices.Contains(before, id) {
				added = append(added, id)
			}
		}
		Expect(added).To(HaveLen(1), "expected exactly one new member in %s", target)
		Expect(getJSON(added[0])).To(HaveKeyWithValue(field, want))
		for i, u := range untouched {
			Expect(members(u)).To(Equal(untouchedBefore[i]), "collection %s must not change", u)
		}
	}

	BeforeEach(func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		addr := listener.Addr().String()
		Expect(listener.Close()).To(Succeed())

		ms = server.NewMockServer(GinkgoLogr, addr)
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		go func() {
			defer GinkgoRecover()
			Expect(ms.Start(ctx)).To(Succeed())
		}()

		srvURL = "http://" + addr
		Eventually(func() error {
			resp, err := http.Get(srvURL + "/redfish/v1/")
			if err != nil {
				return err
			}
			return resp.Body.Close()
		}).Should(Succeed())

		client, err := gofish.ConnectContext(context.Background(), gofish.ClientConfig{
			Endpoint:  srvURL,
			Username:  "admin",
			Password:  "admin",
			BasicAuth: true,
		})
		Expect(err).NotTo(HaveOccurred())
		bmc = &RedfishBaseBMC{client: client}

		DeferCleanup(func() {
			ms.ResetSecureBootState(testSystemURI)
			cancel()
		})
	})

	Describe("GetSecureBootState", func() {
		It("returns the current state from the fixture", func(ctx SpecContext) {
			state, err := bmc.GetSecureBootState(ctx, testSystemURI)
			Expect(err).NotTo(HaveOccurred())
			// Fixture has SecureBootEnable: false, SecureBootMode: UserMode.
			Expect(state.Enabled).To(BeFalse())
			Expect(state.Mode).To(Equal(SecureBootModeUser))
		})
	})

	Describe("SetSecureBootEnabled", func() {
		It("enables Secure Boot via PATCH", func(ctx SpecContext) {
			Expect(bmc.SetSecureBootEnabled(ctx, testSystemURI, true)).To(Succeed())

			state := ms.GetSecureBootState(testSystemURI)
			Expect(state.Enabled).To(BeTrue())
		})

		It("disables Secure Boot via PATCH", func(ctx SpecContext) {
			Expect(bmc.SetSecureBootEnabled(ctx, testSystemURI, true)).To(Succeed())
			Expect(bmc.SetSecureBootEnabled(ctx, testSystemURI, false)).To(Succeed())

			state := ms.GetSecureBootState(testSystemURI)
			Expect(state.Enabled).To(BeFalse())
		})
	})

	Describe("ResetSecureBootKeys", func() {
		It("DeleteAllKeys sets mode to SetupMode and disables SB", func(ctx SpecContext) {
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())

			state := ms.GetSecureBootState(testSystemURI)
			Expect(state.Mode).To(Equal("SetupMode"))
			Expect(state.Enabled).To(BeFalse())
		})

		It("DeletePK sets mode to SetupMode", func(ctx SpecContext) {
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeletePK)).To(Succeed())

			state := ms.GetSecureBootState(testSystemURI)
			Expect(state.Mode).To(Equal("SetupMode"))
		})

		It("ResetAllKeysToDefault restores mode to UserMode", func(ctx SpecContext) {
			// First delete all keys.
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())
			// Then restore defaults.
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetResetAllKeysToDefault)).To(Succeed())

			state := ms.GetSecureBootState(testSystemURI)
			Expect(state.Mode).To(Equal("UserMode"))
		})

		It("DeleteAllKeys makes the deleted members unavailable, not just absent from the collection", func(ctx SpecContext) {
			formerMember := dbBase + "db/Signatures/1"
			Expect(members(dbBase + "db/Signatures")).To(ContainElement(formerMember))

			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())

			Expect(members(dbBase + "db/Signatures")).To(BeEmpty())
			resp, err := http.Get(srvURL + formerMember)
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Body.Close()).To(Succeed())
			Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
		})

		It("ResetAllKeysToDefault restores the platform defaults, not the test fixture", func(ctx SpecContext) {
			// The fixture's db holds one signature but dbDefault holds none; dbx is the reverse.
			Expect(members(dbBase + "db/Signatures")).NotTo(BeEmpty())
			defaultDB := members(dbBase + "dbDefault/Signatures")
			defaultDBX := members(dbBase + "dbxDefault/Signatures")

			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetResetAllKeysToDefault)).To(Succeed())

			Expect(members(dbBase + "db/Signatures")).To(HaveLen(len(defaultDB)))
			dbx := members(dbBase + "dbx/Signatures")
			Expect(dbx).To(HaveLen(len(defaultDBX)))
			for _, member := range dbx {
				Expect(getJSON(member)).To(HaveKey("SignatureString"))
			}
		})
	})

	Describe("EnrollCertificate", func() {
		const fakePEM = "-----BEGIN CERTIFICATE-----\nMIIBxxx\n-----END CERTIFICATE-----\n"

		It("adds the certificate to the PK database only", func(ctx SpecContext) {
			// First put the system in setup mode so PK enrollment is valid.
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())

			expectEnrolled(func() {
				Expect(bmc.EnrollCertificate(ctx, testSystemURI, "PK", fakePEM)).To(Succeed())
			}, dbBase+"PK/Certificates", "CertificateString", fakePEM,
				dbBase+"KEK/Certificates", dbBase+"db/Certificates", dbBase+"dbx/Certificates")
		})

		It("adds the certificate to the db database only", func(ctx SpecContext) {
			expectEnrolled(func() {
				Expect(bmc.EnrollCertificate(ctx, testSystemURI, "db", fakePEM)).To(Succeed())
			}, dbBase+"db/Certificates", "CertificateString", fakePEM,
				dbBase+"KEK/Certificates", dbBase+"PK/Certificates", dbBase+"dbx/Certificates")
		})

		It("accepts the documented lowercase names pk and kek", func(ctx SpecContext) {
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(Succeed())

			expectEnrolled(func() {
				Expect(bmc.EnrollCertificate(ctx, testSystemURI, "pk", fakePEM)).To(Succeed())
			}, dbBase+"PK/Certificates", "CertificateString", fakePEM, dbBase+"KEK/Certificates")
			expectEnrolled(func() {
				Expect(bmc.EnrollCertificate(ctx, testSystemURI, "kek", fakePEM)).To(Succeed())
			}, dbBase+"KEK/Certificates", "CertificateString", fakePEM)
		})

		It("returns an error for an unknown database and enrolls nothing", func(ctx SpecContext) {
			before := members(dbBase + "db/Certificates")
			Expect(bmc.EnrollCertificate(ctx, testSystemURI, "nonexistent", fakePEM)).NotTo(Succeed())
			Expect(members(dbBase + "db/Certificates")).To(Equal(before))
		})
	})

	Describe("EnrollHash", func() {
		const fakeHash = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"

		It("adds the hash to the dbx database only", func(ctx SpecContext) {
			expectEnrolled(func() {
				Expect(bmc.EnrollHash(ctx, testSystemURI, "dbx", fakeHash)).To(Succeed())
			}, dbBase+"dbx/Signatures", "SignatureString", fakeHash, dbBase+"db/Signatures")
		})

		It("adds the hash to the db database only", func(ctx SpecContext) {
			expectEnrolled(func() {
				Expect(bmc.EnrollHash(ctx, testSystemURI, "db", fakeHash)).To(Succeed())
			}, dbBase+"db/Signatures", "SignatureString", fakeHash, dbBase+"dbx/Signatures")
		})

		It("matches database names case-insensitively", func(ctx SpecContext) {
			expectEnrolled(func() {
				Expect(bmc.EnrollHash(ctx, testSystemURI, "DBX", fakeHash)).To(Succeed())
			}, dbBase+"dbx/Signatures", "SignatureString", fakeHash, dbBase+"db/Signatures")
		})

		It("returns an error for an unknown database and enrolls nothing", func(ctx SpecContext) {
			before := members(dbBase + "db/Signatures")
			Expect(bmc.EnrollHash(ctx, testSystemURI, "nonexistent", fakeHash)).NotTo(Succeed())
			Expect(members(dbBase + "db/Signatures")).To(Equal(before))
		})
	})

	Describe("system without a SecureBoot resource", func() {
		// gofish returns (nil, nil) from ComputerSystem.SecureBoot() when the system has
		// no SecureBoot link. Every method must report ErrNotSupported rather than panic.
		It("returns ErrNotSupported instead of panicking", func(ctx SpecContext) {
			ms.RemoveSecureBootLink(testSystemURI)
			DeferCleanup(ms.ResetSystemState, testSystemURI)

			_, err := bmc.GetSecureBootState(ctx, testSystemURI)
			Expect(err).To(MatchError(ErrNotSupported))
			Expect(bmc.SetSecureBootEnabled(ctx, testSystemURI, true)).To(MatchError(ErrNotSupported))
			Expect(bmc.ResetSecureBootKeys(ctx, testSystemURI, SecureBootResetDeleteAllKeys)).To(MatchError(ErrNotSupported))
			Expect(bmc.EnrollCertificate(ctx, testSystemURI, "db", "pem")).To(MatchError(ErrNotSupported))
			Expect(bmc.EnrollHash(ctx, testSystemURI, "db", "hash")).To(MatchError(ErrNotSupported))
		})
	})
})
