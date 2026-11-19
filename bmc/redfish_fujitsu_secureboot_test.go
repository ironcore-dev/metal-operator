// SPDX-FileCopyrightText: 2026 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Fujitsu Secure Boot", func() {
	// The Fujitsu iRMC SecureBoot resource (captured from a PRIMERGY RX2540 M8, 3.13S) has
	// no SecureBootDatabases, no ResetKeys action and a read-only SecureBootEnable. The
	// write operations must report ErrNotSupported without touching the BMC; the embedded
	// base is deliberately nil, so a stub that delegated to it would panic.
	var fujitsu *FujitsuRedfishBMC

	BeforeEach(func() {
		fujitsu = &FujitsuRedfishBMC{}
	})

	It("does not support certificate enrollment", func(ctx SpecContext) {
		Expect(fujitsu.EnrollCertificate(ctx, testSystemURI, "db", "pem")).To(MatchError(ErrNotSupported))
	})

	It("does not support hash enrollment", func(ctx SpecContext) {
		Expect(fujitsu.EnrollHash(ctx, testSystemURI, "dbx", "hash")).To(MatchError(ErrNotSupported))
	})

	It("does not support resetting keys", func(ctx SpecContext) {
		for _, resetType := range []SecureBootResetType{
			SecureBootResetDeletePK,
			SecureBootResetDeleteAllKeys,
			SecureBootResetResetAllKeysToDefault,
		} {
			Expect(fujitsu.ResetSecureBootKeys(ctx, testSystemURI, resetType)).To(MatchError(ErrNotSupported), string(resetType))
		}
	})

	It("does not support enabling or disabling through the Redfish property", func(ctx SpecContext) {
		Expect(fujitsu.SetSecureBootEnabled(ctx, testSystemURI, true)).To(MatchError(ErrNotSupported))
		Expect(fujitsu.SetSecureBootEnabled(ctx, testSystemURI, false)).To(MatchError(ErrNotSupported))
	})
})
