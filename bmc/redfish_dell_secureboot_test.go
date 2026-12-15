// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"

	"github.com/ironcore-dev/metal-operator/bmc/mock/server"
)

var _ = Describe("Dell Secure Boot", func() {
	var (
		ms   *server.MockServer
		dell *DellRedfishBMC
		// failBiosReads is the number of upcoming GETs of the current Bios resource that
		// answer 503. A count rather than a flag lets a spec fail only the policy read and
		// let the write path's own Bios read succeed, so a swallowed error shows up as a
		// BIOS write instead of being masked by a second failure.
		failBiosReads int
		dellProxy     *httptest.Server
		// biosWrites records every non-GET request that reaches the Bios resources, so
		// a spec can assert that nothing was written even when the mock would ignore it.
		biosWrites []string
	)

	BeforeEach(func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		addr := listener.Addr().String()
		Expect(listener.Close()).To(Succeed())

		ms = server.NewMockServer(GinkgoLogr, addr)
		mockCtx, cancel := context.WithCancel(context.Background())
		go func() {
			defer GinkgoRecover()
			Expect(ms.Start(mockCtx)).To(Succeed())
		}()
		mockURL := "http://" + addr
		Eventually(func() error {
			resp, err := http.Get(mockURL + "/redfish/v1/")
			if err != nil {
				return err
			}
			return resp.Body.Close()
		}).Should(Succeed())

		// Reverse proxy in front of the mock so a spec can make only reads of the current
		// Bios resource fail with 503, as iDRAC does while its BIOS settings are being
		// processed. Bios/Settings stays reachable, so a write that should not happen
		// would succeed and be recorded in biosWrites instead of failing by accident.
		target, err := url.Parse(mockURL)
		Expect(err).NotTo(HaveOccurred())
		proxy := httputil.NewSingleHostReverseProxy(target)
		failBiosReads = 0
		biosWrites = nil
		dellProxy = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && strings.Contains(r.URL.Path, "/Bios") {
				biosWrites = append(biosWrites, r.Method+" "+r.URL.Path)
			}
			if failBiosReads > 0 && r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/Bios") {
				failBiosReads--
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			proxy.ServeHTTP(w, r)
		}))

		client, err := gofish.ConnectContext(context.Background(), gofish.ClientConfig{
			Endpoint:  dellProxy.URL,
			Username:  "admin",
			Password:  "admin",
			BasicAuth: true,
		})
		Expect(err).NotTo(HaveOccurred())
		dell = &DellRedfishBMC{RedfishBaseBMC: &RedfishBaseBMC{client: client}}

		DeferCleanup(func() {
			ms.ResetSecureBootState(testSystemURI)
			ms.ResetBIOSSettings("437XR1138R2")
			ms.ResetSystemState(testSystemURI)
			dellProxy.Close()
			cancel()
		})
	})

	Describe("SetSecureBootEnabled", func() {
		It("stages the SecureBoot BIOS attribute and leaves SecureBootEnable untouched", func(ctx SpecContext) {
			before := ms.GetSecureBootState(testSystemURI)

			Expect(dell.SetSecureBootEnabled(ctx, testSystemURI, true)).To(Succeed())

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBoot", "Enabled"))
			// SecureBootEnable is read-only on Dell (SYS427): it must not be PATCHed.
			Expect(ms.GetSecureBootState(testSystemURI).Enabled).To(Equal(before.Enabled))
		})

		It("stages Disabled when disabling", func(ctx SpecContext) {
			Expect(dell.SetSecureBootEnabled(ctx, testSystemURI, false)).To(Succeed())

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBoot", "Disabled"))
		})
	})

	Describe("EnsureCustomKeyPolicy", func() {
		It("stages SecureBootPolicy=Custom when the policy is Standard", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Standard")

			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(Succeed())

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBootPolicy", "Custom"))
		})

		It("stages SecureBootPolicy=Custom when the policy attribute is absent", func(ctx SpecContext) {
			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(Succeed())

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBootPolicy", "Custom"))
		})

		It("does nothing when the policy is already Custom", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Custom")

			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(Succeed())

			Expect(biosWrites).To(BeEmpty(), "no BIOS write may be attempted when the policy is already Custom")
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(BeEmpty())
		})

		It("replaces a pending Standard policy even though the applied policy is Custom", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Custom")
			Expect(dell.SetBiosAttributesOnReset(ctx, testSystemURI, schemas.SettingsAttributes{"SecureBootPolicy": "Standard"})).To(Succeed())
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBootPolicy", "Standard"))

			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(Succeed())

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBootPolicy", "Custom"),
				"the next reboot would otherwise switch the server back to Standard")
		})

		It("returns ErrNotSupported and does not panic when the system has no Bios resource", func(ctx SpecContext) {
			ms.RemoveBiosLink(testSystemURI)

			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(MatchError(ErrNotSupported))
			Expect(dell.SetSecureBootEnabled(ctx, testSystemURI, true)).To(MatchError(ErrNotSupported))
			Expect(biosWrites).To(BeEmpty())
		})

		It("returns the error and writes nothing when the policy cannot be read", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Standard")
			failBiosReads = 1

			err := dell.EnsureCustomKeyPolicy(ctx, testSystemURI)

			Expect(err).To(HaveOccurred())
			Expect(err).NotTo(MatchError(ErrNotSupported))
			Expect(biosWrites).To(BeEmpty(), "an unknown policy must not lead to a blind BIOS write")
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(BeEmpty())
		})

		It("returns ErrNotSupported when the system has no SecureBoot resource", func(ctx SpecContext) {
			ms.RemoveSecureBootLink(testSystemURI)

			Expect(dell.EnsureCustomKeyPolicy(ctx, testSystemURI)).To(MatchError(ErrNotSupported))
			Expect(biosWrites).To(BeEmpty())
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(BeEmpty())
		})
	})

	Describe("GetSecureBootState", func() {
		It("reports the SecureBootPolicy BIOS attribute", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Custom")

			state, err := dell.GetSecureBootState(ctx, testSystemURI)

			Expect(err).NotTo(HaveOccurred())
			Expect(state.Policy).To(Equal(SecureBootPolicyCustom))
			Expect(state.Mode).To(Equal(SecureBootMode("UserMode")))
		})

		It("leaves Policy empty when the attribute is absent", func(ctx SpecContext) {
			state, err := dell.GetSecureBootState(ctx, testSystemURI)

			Expect(err).NotTo(HaveOccurred())
			Expect(state.Policy).To(BeEmpty())
			Expect(state.Mode).To(Equal(SecureBootMode("UserMode")))
		})

		It("degrades gracefully when the BIOS resource returns 503", func(ctx SpecContext) {
			ms.SetBIOSAttribute(testSystemURI, "SecureBootPolicy", "Custom")
			failBiosReads = 1

			state, err := dell.GetSecureBootState(ctx, testSystemURI)

			Expect(err).NotTo(HaveOccurred())
			Expect(state.Policy).To(BeEmpty(), "the policy must not be guessed when it cannot be read")
			Expect(state.Mode).To(Equal(SecureBootMode("UserMode")), "base Secure Boot fields must still be returned")
		})

		It("still returns the base state when the system has no Bios resource", func(ctx SpecContext) {
			ms.RemoveBiosLink(testSystemURI)

			state, err := dell.GetSecureBootState(ctx, testSystemURI)

			Expect(err).NotTo(HaveOccurred())
			Expect(state.Policy).To(BeEmpty())
			Expect(state.Mode).To(Equal(SecureBootMode("UserMode")))
		})

		It("returns ErrNotSupported when the system has no SecureBoot resource", func(ctx SpecContext) {
			ms.RemoveSecureBootLink(testSystemURI)

			_, err := dell.GetSecureBootState(ctx, testSystemURI)

			Expect(err).To(MatchError(ErrNotSupported))
		})
	})

	Describe("a power operation superseded by ResetSystemState", func() {
		// Secure Boot flows reset the host several times in a row. A reset that is still
		// in flight when the next test calls ResetSystemState must not leak into it.
		restart := func() {
			GinkgoHelper()
			resp, err := http.Post(dellProxy.URL+testSystemURI+"/Actions/ComputerSystem.Reset",
				"application/json", strings.NewReader(`{"ResetType":"ForceRestart"}`))
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Body.Close()).To(Succeed())
			Expect(resp.StatusCode).To(Equal(http.StatusAccepted))
		}

		It("does not apply the staged BIOS settings", func(ctx SpecContext) {
			Expect(dell.SetSecureBootEnabled(ctx, testSystemURI, true)).To(Succeed())
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBoot", "Enabled"))

			By("holding the restart worker so it cannot finish before it is superseded")
			release := ms.HoldPowerOperations()
			DeferCleanup(release)
			restart()

			By("superseding the restart, then letting the stale worker run to completion")
			ms.ResetSystemState(testSystemURI)
			release()
			ms.WaitForPowerOperations()

			By("checking that the stale restart did not apply the pending settings")
			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(HaveKeyWithValue("SecureBoot", "Enabled"))
		})

		It("still applies the staged BIOS settings when the restart is not superseded", func(ctx SpecContext) {
			Expect(dell.SetSecureBootEnabled(ctx, testSystemURI, true)).To(Succeed())

			restart()
			ms.WaitForPowerOperations()

			Expect(ms.GetPendingBIOSAttributes(testSystemURI)).To(BeEmpty())
		})
	})
})
