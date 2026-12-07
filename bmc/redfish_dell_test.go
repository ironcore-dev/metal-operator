// SPDX-FileCopyrightText: 2025 Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"
)

// testCertPEM has the serial of the DigiCert Global Root G2 cert installed on the test iDRAC.
// Generated with: openssl req -x509 -newkey rsa:2048 -keyout /dev/null -out /dev/stdout \
//
//	-days 1 -nodes -subj /CN=test -set_serial 0x033AF1E6A711A9A0BB2864B11D09FAE5
const testCertPEM = `-----BEGIN CERTIFICATE-----
MIIC2jCCAcKgAwIBAgIQAzrx5qcRqaC7KGSxHQn65TANBgkqhkiG9w0BAQsFADAP
MQ0wCwYDVQQDDAR0ZXN0MB4XDTI2MTIwNzE1MjMwOFoXDTI2MTIwODE1MjMwOFow
DzENMAsGA1UEAwwEdGVzdDCCASIwDQYJKoZIhvcNAQEBBQADggEPADCCAQoCggEB
AKN2fsDg1glGjp62ho7DLAnv5SG/39g6BS1yvGznPOzt3vndOBohlv/6mwuDF5Vk
9TCwyIciI/zzuL9BLCfhQUi6c5yyH9zaie6jptiImF/1GPI3zmbsoe+lJSPEehpr
eDb6aqlCj/F2SWFVKH5vRw7wLFEc73QCRJ6LolYMcuTk+DHBS7uMOz9uxU2whv/P
lTl9jNoW2U8WF4WkAeglCM/aJwr+fE4KU835Vsy31DFm4a7Vz6mNQ3FiV5WzDuUK
gx7FAptTMLJJ1q/5dj23NIAHd6aAp8DHUpd+NwwBCP9FUXuIpwg0LC4E9wdVdqLu
eJQqybaEOMRWsVZ+kK09CRcCAwEAAaMyMDAwHQYDVR0OBBYEFLibH7uxwXmm9Ij/
3FKiFWzEbDiNMA8GA1UdEwEB/wQFMAMBAf8wDQYJKoZIhvcNAQELBQADggEBABsn
FGOhciSOLA6VTOXSCJddIr5xwBZJM5XNVIIRSmwBGXlAED5pcitzbhKK780rjUCw
+Od1DJD++L6S0YGtsiB/nZQfjzX59O8k6377Tu9AY9zDLTgZ8B8eNesc+wPt4RAN
zDhCwM+nayiVf79GZTqTulEsf3rhuH0xS2AiKptDEtjApB/z8BTtw10Hzk+U8Q4a
lHvpz7zE0cIVDTAIYNphPSgrH19o/H/BsPDLGVmszmq552XEiYs3NrsFa/DZXEtk
ArpSNPfvxYnUDrX/dLshRS6bbHS8f3WZzqBBWxeGdFxr3yqXSftWQwz6iP2Pvckg
HCYlYpOA45aF74mdr8o=
-----END CERTIFICATE-----`

var testCertSerial, _ = new(big.Int).SetString("033AF1E6A711A9A0BB2864B11D09FAE5", 16)

// otherCertPEM has serial 0x01. Generated with: openssl req -x509 -newkey rsa:2048 -keyout /dev/null -out /dev/stdout \
//
//	-days 1 -nodes -subj /CN=other -set_serial 0x01
const otherCertPEM = `-----BEGIN CERTIFICATE-----
MIICzTCCAbWgAwIBAgIBATANBgkqhkiG9w0BAQsFADAQMQ4wDAYDVQQDDAVvdGhl
cjAeFw0yNjEyMDcxNTIzMTVaFw0yNjEyMDgxNTIzMTVaMBAxDjAMBgNVBAMMBW90
aGVyMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAz30kAjTh5XGxwZNr
bO9+8Yzy3y5mtz6BxJFJhqN0GLmTaShpBV4YPvV8nF/nZ+zlsAfH0yDI9V2PLDNN
e2ZgvANfEg5rtq9Wo/WbV4/8AW1Hj7rqSqlurJEcVP3FZJw8PnecsIpqXEe6QuP+
TkI452AGOejKh9ZNt8I2k20aDB7LLJYkL3ivrPs57GjoVrwcggDematLCLZtgJ4S
ggUOYoMbZA+qfrvSt3cJ/3shDNJLw6YPWJ+AIr+yjsLpQIcjeo1nnzzLIY/uQrfY
h24xl8rwP42rPgqFb21m7MrtyqO7jDKVflAMrflStXPLwccPxMbjvtliiZ/zEFiP
tpd9+wIDAQABozIwMDAdBgNVHQ4EFgQUCVhbUdVHyMMinS+VsdWEUV36u4UwDwYD
VR0TAQH/BAUwAwEB/zANBgkqhkiG9w0BAQsFAAOCAQEAV90j6rZLZCkxy2sigEu9
0GQzbz9vBBFKvl60mt27eJ/flSPGu0d+8WgbDtSjoPeGss40Bir3xzDOtqF1+Zf3
VsUlCs0N2yZmavhTIGkYBxIyDmD9htK+B6zMaV3/Awp1QD70lkQiHRXYnibIQTp6
jRK/LK5RcT4ctqUIBUPMbeawQOCG1XV8MgJYux/CEthEhA4lCQfdy/NfHYv8eOsg
jxv9JahKwWjk6UfGD0qP22/4be4BHw1BcYed+v8EB1vsY2PThkrNFKpplkhVcOJz
gaeV80CS9yAM5C+byxnNq8YloW+X8GfYaUP7/0P2KL9L6yjDxkbLSO/z17sknzjl
ZA==
-----END CERTIFICATE-----`

// certPostBody wraps pem with newlines escaped as literal \n, as in BMCSettings values.
func certPostBody(pem string) string {
	escaped := strings.ReplaceAll(pem, "\n", `\n`)
	return fmt.Sprintf(`{"CertificateType":"PEM","CertificateString":"%s"}`, escaped)
}

// bios036Error mirrors the iDRAC response to POSTing an already installed cert.
func bios036Error() *schemas.Error {
	body := []byte(`{"error":{"code":"Base.1.0.GeneralError","message":"A general error has occurred.",` +
		`"@Message.ExtendedInfo":[{"MessageId":"IDRAC.2.9.BIOS036","Message":"The PK certificate is already available.","Severity":"Informational"}]}}`)
	err := schemas.ConstructError(422, body)
	var gofishErr *schemas.Error
	errors.As(err, &gofishErr)
	return gofishErr
}

type certMember struct {
	SerialNumber string
	IssuerCN     string // Issuer.CommonName; empty means the field is omitted
}

func certCollectionHandler(members map[string]certMember) http.Handler {
	const collURI = "/redfish/v1/AccountService/ActiveDirectory/Certificates"
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(serviceRootJSON())
	})
	mux.HandleFunc(collURI, func(w http.ResponseWriter, _ *http.Request) {
		type member struct {
			ODataID string `json:"@odata.id"`
		}
		memberList := make([]member, 0, len(members))
		for _, uri := range slices.Sorted(maps.Keys(members)) {
			memberList = append(memberList, member{ODataID: uri})
		}
		body, _ := json.Marshal(map[string]any{"Members": memberList})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
	for uri, m := range members {
		mux.HandleFunc(uri, func(w http.ResponseWriter, _ *http.Request) {
			cert := map[string]any{"SerialNumber": m.SerialNumber}
			if m.IssuerCN != "" {
				cert["Issuer"] = map[string]string{"CommonName": m.IssuerCN}
			}
			body, _ := json.Marshal(cert)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		})
	}
	return mux
}

func newTestGofish(server *httptest.Server) schemas.Client {
	client, err := gofish.ConnectContext(context.Background(), gofish.ClientConfig{
		Endpoint:   server.URL,
		Username:   "admin",
		Password:   "admin",
		BasicAuth:  true,
		HTTPClient: server.Client(),
	})
	Expect(err).NotTo(HaveOccurred())
	return client.GetService().GetClient()
}

var _ = Describe("Dell OEM", func() {
	var dell *DellRedfishBMC

	BeforeEach(func() {
		dell = &DellRedfishBMC{}
	})

	Describe("GetUpdateRequestBody", func() {
		It("should create request body with correct parameters", func() {
			params := &schemas.UpdateServiceSimpleUpdateParameters{
				ImageURI:    "http://example.com/firmware.bin",
				Username:    "admin",
				Password:    "password",
				ForceUpdate: true,
				Targets:     []string{"/redfish/v1/UpdateService/Actions/UpdateService.SimpleUpdate"},
			}

			body := dell.dellBuildRequestBody(params)

			Expect(body.ImageURI).To(Equal(params.ImageURI))
			Expect(body.Username).To(Equal(params.Username))
			Expect(body.Password).To(Equal(params.Password))
			Expect(body.ForceUpdate).To(Equal(params.ForceUpdate))
			Expect(body.Targets).To(Equal(params.Targets))
			Expect(body.RedfishOperationApplyTime).To(Equal(schemas.ImmediateOperationApplyTime))
		})
	})

	Describe("GetUpdateTaskMonitorURI", func() {
		It("should extract URI from Location header", func() {
			resp := &http.Response{
				Header: make(http.Header),
				Body:   io.NopCloser(strings.NewReader("")),
			}
			resp.Header.Set("Location", "/redfish/v1/TaskService/Tasks/1")

			uri, err := dell.dellExtractTaskMonitorURI(resp)
			Expect(err).ToNot(HaveOccurred())
			Expect(uri).To(Equal("/redfish/v1/TaskService/Tasks/1"))
		})

		It("should extract URI from response body", func() {
			resp := &http.Response{
				Header: make(http.Header),
				Body:   io.NopCloser(strings.NewReader(`{"@odata.id": "/redfish/v1/TaskService/Tasks/2"}`)),
			}

			uri, err := dell.dellExtractTaskMonitorURI(resp)
			Expect(err).ToNot(HaveOccurred())
			Expect(uri).To(Equal("/redfish/v1/TaskService/Tasks/2"))
		})

		It("should return error when no URI found", func() {
			resp := &http.Response{
				Header: make(http.Header),
				Body:   io.NopCloser(strings.NewReader("{}")),
			}

			_, err := dell.dellExtractTaskMonitorURI(resp)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unable to extract task monitor URI"))
		})
	})

	Describe("dellBuildRepositoryUpdateRequestBody", func() {
		It("should build the request body with correct field encodings", func() {
			params := &RepositoryUpdateParameters{
				ShareType:         "HTTPS",
				IPAddress:         "example.com",
				ShareName:         "share",
				CatalogFile:       "Catalog.xml",
				UserName:          "admin",
				Password:          "secret",
				Workgroup:         "WORKGROUP",
				IgnoreCertWarning: true,
				ApplyUpdate:       true,
				RebootNeeded:      true,
			}

			body := dellBuildRepositoryUpdateRequestBody(params)

			Expect(body.ShareType).To(Equal("HTTPS"))
			Expect(body.IPAddress).To(Equal("example.com"))
			Expect(body.ShareName).To(Equal("share"))
			Expect(body.CatalogFile).To(Equal("Catalog.xml"))
			Expect(body.UserName).To(Equal("admin"))
			Expect(body.Password).To(Equal("secret"))
			Expect(body.Workgroup).To(Equal("WORKGROUP"))
			Expect(body.IgnoreCertWarning).To(Equal("On"))
			Expect(body.ApplyUpdate).To(Equal("True"))
			Expect(body.RebootNeeded).To(BeTrue())
		})

		It("should render false booleans as \"False\"", func() {
			body := dellBuildRepositoryUpdateRequestBody(&RepositoryUpdateParameters{})
			Expect(body.IgnoreCertWarning).To(Equal("Off"))
			Expect(body.ApplyUpdate).To(Equal("False"))
			Expect(body.ApplySameVersions).To(BeFalse())
			Expect(body.ApplyDowngradeVersions).To(BeFalse())
		})

		It("should encode ApplySameVersions and ApplyDowngradeVersions as native JSON booleans", func() {
			// A real iDRAC rejects the PascalCase string encoding Dell's docs show for
			// other fields here ("...ApplyDowngradeVersions is invalid...of a different
			// type than the property can accept"), so these two must stay real bools.
			body := dellBuildRepositoryUpdateRequestBody(&RepositoryUpdateParameters{
				ApplySameVersions:      true,
				ApplyDowngradeVersions: true,
			})
			Expect(body.ApplySameVersions).To(BeTrue())
			Expect(body.ApplyDowngradeVersions).To(BeTrue())
		})
	})

	Describe("dellRepositoryActionTarget", func() {
		It("should build the action URI under the system's OEM software installation service", func() {
			target := dellRepositoryActionTarget("/redfish/v1/Systems/1", "InstallFromRepository")
			Expect(target).To(Equal("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.InstallFromRepository"))
		})

		It("should normalize a trailing slash on the system URI", func() {
			target := dellRepositoryActionTarget("/redfish/v1/Systems/1/", "GetRepoBasedUpdateList")
			Expect(target).To(Equal("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.GetRepoBasedUpdateList"))
		})
	})

	Describe("dellExtractJobID", func() {
		It("should extract the job ID from the Location header", func() {
			resp := &http.Response{
				Header: make(http.Header),
				Body:   io.NopCloser(strings.NewReader("")),
			}
			resp.Header.Set("Location", "/redfish/v1/Managers/BMC/Oem/Dell/Jobs/JID_1234")

			jobID, err := dellExtractJobID(resp)
			Expect(err).ToNot(HaveOccurred())
			Expect(jobID).To(Equal("JID_1234"))
		})

		It("should return an error when no Location header is present", func() {
			resp := &http.Response{
				Header: make(http.Header),
				Body:   io.NopCloser(strings.NewReader("")),
			}

			_, err := dellExtractJobID(resp)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("no Location header"))
		})
	})

	Describe("dellPackageListHasPendingPackages", func() {
		It("should return false for an empty package list", func() {
			Expect(dellPackageListHasPendingPackages("")).To(BeFalse())
			Expect(dellPackageListHasPendingPackages("   ")).To(BeFalse())
		})

		It("should return true when a PACKAGE element is present", func() {
			Expect(dellPackageListHasPendingPackages("<PACKAGELIST><PACKAGE NAME=\"BIOS\"/></PACKAGELIST>")).To(BeTrue())
		})

		It("should return true when an INSTANCE element is present", func() {
			Expect(dellPackageListHasPendingPackages("<INSTANCE CLASSNAME=\"foo\"/>")).To(BeTrue())
		})

		It("should return false when no package/instance element is present", func() {
			Expect(dellPackageListHasPendingPackages("<UpdateList></UpdateList>")).To(BeFalse())
		})
	})

	Describe("DellJob classification", func() {
		DescribeTable("IsCompleted",
			func(job *DellJob, expected bool) {
				Expect(job.IsCompleted()).To(Equal(expected))
			},
			Entry("Completed state", &DellJob{State: "Completed"}, true),
			Entry("RebootCompleted state", &DellJob{State: "RebootCompleted"}, true),
			Entry("Running state", &DellJob{State: "Running"}, false),
			Entry("CompletedWithErrors state", &DellJob{State: "CompletedWithErrors"}, false),
		)

		DescribeTable("IsFailed",
			func(job *DellJob, expected bool) {
				Expect(job.IsFailed()).To(Equal(expected))
			},
			Entry("Failed state", &DellJob{State: "Failed"}, true),
			Entry("CompletedWithErrors state", &DellJob{State: "CompletedWithErrors"}, true),
			Entry("RebootFailed state", &DellJob{State: "RebootFailed"}, true),
			Entry("Running state with no failure message", &DellJob{State: "Running", Message: "Job execution in progress."}, false),
			Entry("Running state with a failure message", &DellJob{State: "Running", Message: "Unable to apply the update."}, false),
			Entry("Completed state", &DellJob{State: "Completed"}, false),
		)

		DescribeTable("IsTerminal",
			func(job *DellJob, expected bool) {
				Expect(job.IsTerminal()).To(Equal(expected))
			},
			Entry("Completed state", &DellJob{State: "Completed"}, true),
			Entry("Failed state", &DellJob{State: "Failed"}, true),
			Entry("RebootCompleted state", &DellJob{State: "RebootCompleted"}, true),
			Entry("Running state", &DellJob{State: "Running"}, false),
			Entry("Scheduled state", &DellJob{State: "Scheduled"}, false),
		)

		DescribeTable("IsScheduled",
			func(job *DellJob, expected bool) {
				Expect(job.IsScheduled()).To(Equal(expected))
			},
			Entry("Scheduled state", &DellJob{State: "Scheduled"}, true),
			Entry("Running state", &DellJob{State: "Running"}, false),
			Entry("Completed state", &DellJob{State: "Completed"}, false),
			Entry("Failed state", &DellJob{State: "Failed"}, false),
		)
	})

	Describe("InstallFirmwareFromRepository", func() {
		It("should return the job ID on a successful 202 response", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.InstallFromRepository",
				func(w http.ResponseWriter, r *http.Request) {
					Expect(r.Method).To(Equal(http.MethodPost))
					w.Header().Set("Location", "/redfish/v1/Managers/BMC/Oem/Dell/Jobs/JID_5678")
					w.WriteHeader(http.StatusAccepted)
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			jobID, isFatal, err := dell.InstallFirmwareFromRepository(context.Background(), "/redfish/v1/Systems/1", &RepositoryUpdateParameters{})
			Expect(err).ToNot(HaveOccurred())
			Expect(isFatal).To(BeFalse())
			Expect(jobID).To(Equal("JID_5678"))
		})

		It("should return a fatal error on a non-202 response", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.InstallFromRepository",
				func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "bad request", http.StatusBadRequest)
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			_, isFatal, err := dell.InstallFirmwareFromRepository(context.Background(), "/redfish/v1/Systems/1", &RepositoryUpdateParameters{})
			Expect(err).To(HaveOccurred())
			Expect(isFatal).To(BeTrue())
		})

		It("should return a fatal error when the connection is dropped mid-response", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.InstallFromRepository",
				func(w http.ResponseWriter, r *http.Request) {
					// Hijack and close the connection immediately to simulate a dropped response.
					hj, ok := w.(http.Hijacker)
					if !ok {
						http.Error(w, "hijack not supported", http.StatusInternalServerError)
						return
					}
					conn, _, _ := hj.Hijack()
					_ = conn.Close()
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			_, isFatal, err := dell.InstallFirmwareFromRepository(context.Background(), "/redfish/v1/Systems/1", &RepositoryUpdateParameters{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("failed to issue repository firmware install"))
			Expect(isFatal).To(BeTrue())
		})
	})

	Describe("GetRepositoryUpdateList", func() {
		It("should report pending packages from a 200 response", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.GetRepoBasedUpdateList",
				func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.Write([]byte(`{"PackageList": "<PACKAGELIST><PACKAGE NAME=\"BIOS\"/></PACKAGELIST>"}`)) //nolint:errcheck
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			hasPending, packageList, err := dell.GetRepositoryUpdateList(context.Background(), "/redfish/v1/Systems/1")
			Expect(err).ToNot(HaveOccurred())
			Expect(hasPending).To(BeTrue())
			Expect(packageList).To(ContainSubstring("<PACKAGE"))
		})

		It("should treat a \"no match catalog\" error response as no pending packages", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.GetRepoBasedUpdateList",
				func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "Unable to find match catalog file.", http.StatusBadRequest)
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			hasPending, packageList, err := dell.GetRepositoryUpdateList(context.Background(), "/redfish/v1/Systems/1")
			Expect(err).ToNot(HaveOccurred())
			Expect(hasPending).To(BeFalse())
			Expect(packageList).To(BeEmpty())
		})

		It("should treat a SUP029 error response as no pending packages", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.GetRepoBasedUpdateList",
				func(w http.ResponseWriter, r *http.Request) {
					// Real iDRAC response body, captured from a live cluster: SUP029 is a
					// benign "firmware already matches the repository" message (Dell KB
					// 000200053), not a fatal error.
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					w.Write([]byte(`{"error":{"@Message.ExtendedInfo":[{"Message":"Unable to complete the operation because the catalog name entered has either unsupported firmware packages or same version installed on the server.","MessageArgs":[],"MessageArgs@odata.count":0,"MessageId":"IDRAC.2.9.SUP029","RelatedProperties":[],"RelatedProperties@odata.count":0,"Resolution":"Make sure a valid catalog is used which has applicable and supported Windows Update Packages in the repository.","Severity":"Warning"}],"code":"Base.1.12.GeneralError","message":"A general error has occurred. See ExtendedInfo for more information"}}`)) //nolint:errcheck
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			hasPending, packageList, err := dell.GetRepositoryUpdateList(context.Background(), "/redfish/v1/Systems/1")
			Expect(err).ToNot(HaveOccurred())
			Expect(hasPending).To(BeFalse())
			Expect(packageList).To(BeEmpty())
		})

		It("should return an error on an unrelated failure response", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Systems/1/Oem/Dell/DellSoftwareInstallationService/Actions/DellSoftwareInstallationService.GetRepoBasedUpdateList",
				func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "internal error", http.StatusInternalServerError)
				})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			_, _, err := dell.GetRepositoryUpdateList(context.Background(), "/redfish/v1/Systems/1")
			Expect(err).To(HaveOccurred())
		})
	})

	Describe("ListJobs and GetJob", func() {
		It("should list job IDs and retrieve a job's details", func() {
			mux := http.NewServeMux()
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Managers", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(managersCollectionJSON([]string{"/redfish/v1/Managers/BMC"})) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Managers/BMC", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(managerJSON("BMC", 0, nil)) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Managers/BMC/Oem/Dell/Jobs", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"Members": [{"@odata.id": "/redfish/v1/Managers/BMC/Oem/Dell/Jobs/JID_1234"}]}`)) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/Managers/BMC/Oem/Dell/Jobs/JID_1234", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"Id": "JID_1234", "Name": "Repository Update", "JobType": "RepositoryUpdate", "JobState": "Running", "Message": "Job execution in progress.", "PercentComplete": 50}`)) //nolint:errcheck
			})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)

			jobIDs, err := dell.ListJobs(context.Background(), "")
			Expect(err).ToNot(HaveOccurred())
			Expect(jobIDs).To(Equal([]string{"JID_1234"}))

			job, err := dell.GetJob(context.Background(), "", "JID_1234")
			Expect(err).ToNot(HaveOccurred())
			Expect(job.ID).To(Equal("JID_1234"))
			Expect(job.Name).To(Equal("Repository Update"))
			Expect(job.JobType).To(Equal("RepositoryUpdate"))
			Expect(job.State).To(Equal("Running"))
			Expect(job.Message).To(Equal("Job execution in progress."))
			Expect(job.PercentComplete).To(Equal(int32(50)))
		})
	})

	Describe("CreateEventSubscription", func() {
		addBaseHandlers := func(mux *http.ServeMux) {
			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(serviceRootWithEventServiceJSON()) //nolint:errcheck
			})
			mux.HandleFunc("/redfish/v1/EventService", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(eventServiceJSON()) //nolint:errcheck
			})
		}

		It("should set EventTypes to MetricReport for MetricReport format subscriptions (iDRAC 10 fix)", func() {
			var capturedBody []byte
			mux := http.NewServeMux()
			addBaseHandlers(mux)
			mux.HandleFunc("/redfish/v1/EventService/Subscriptions", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					capturedBody, _ = io.ReadAll(r.Body)
					w.Header().Set("Location", "/redfish/v1/EventService/Subscriptions/new-1")
					w.WriteHeader(http.StatusCreated)
					return
				}
			})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			_, err := dell.CreateEventSubscription(context.Background(), "https://example.com/events", schemas.MetricReportEventFormatType, schemas.DeliveryRetryPolicy("RetryForever"))
			Expect(err).NotTo(HaveOccurred())

			var posted map[string]any
			Expect(json.Unmarshal(capturedBody, &posted)).To(Succeed())
			Expect(posted["EventTypes"]).To(ConsistOf("MetricReport"))
		})

		It("should not set EventTypes for Event format subscriptions", func() {
			var capturedBody []byte
			mux := http.NewServeMux()
			addBaseHandlers(mux)
			mux.HandleFunc("/redfish/v1/EventService/Subscriptions", func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					capturedBody, _ = io.ReadAll(r.Body)
					w.Header().Set("Location", "/redfish/v1/EventService/Subscriptions/new-1")
					w.WriteHeader(http.StatusCreated)
					return
				}
			})

			server := httptest.NewServer(mux)
			defer server.Close()

			dell.RedfishBaseBMC = newTestRedfishBMC(server)
			_, err := dell.CreateEventSubscription(context.Background(), "https://example.com/events", schemas.EventEventFormatType, schemas.DeliveryRetryPolicy("RetryForever"))
			Expect(err).NotTo(HaveOccurred())

			var posted map[string]any
			Expect(json.Unmarshal(capturedBody, &posted)).To(Succeed())
			Expect(posted).NotTo(HaveKey("EventTypes"))
		})
	})

	Describe("cert POST idempotency (BIOS036)", func() {
		const collectionURI = "/redfish/v1/AccountService/ActiveDirectory/Certificates"
		const postKey = "POST " + collectionURI

		Describe("pemCertIdentity", func() {
			It("extracts the correct serial and issuer CN from a valid cert POST body", func() {
				serial, issuerCN, err := pemCertIdentity(certPostBody(testCertPEM))
				Expect(err).NotTo(HaveOccurred())
				Expect(serial.Cmp(testCertSerial)).To(Equal(0))
				Expect(issuerCN).To(Equal("test"))
			})

			It("accepts a map-valued attribute and marshals it to JSON", func() {
				// SetBMCAttributesImmediately may pass map[string]any values.
				mapVal := map[string]any{
					"CertificateType":   "PEM",
					"CertificateString": strings.ReplaceAll(testCertPEM, "\n", `\n`),
				}
				serial, issuerCN, err := pemCertIdentity(mapVal)
				Expect(err).NotTo(HaveOccurred())
				Expect(serial.Cmp(testCertSerial)).To(Equal(0))
				Expect(issuerCN).To(Equal("test"))
			})

			It("returns an error for an unsupported scalar value", func() {
				_, _, err := pemCertIdentity(42)
				Expect(err).To(MatchError(ContainSubstring("expected string or map value")))
			})

			It("returns an error when the JSON body is malformed", func() {
				_, _, err := pemCertIdentity("{not valid json")
				Expect(err).To(MatchError(ContainSubstring("failed to unmarshal")))
			})

			It("returns an error when CertificateString contains no PEM block", func() {
				_, _, err := pemCertIdentity(`{"CertificateType":"PEM","CertificateString":"not a cert"}`)
				Expect(err).To(MatchError(ContainSubstring("failed to decode PEM block")))
			})

			It("parses only the first PEM block when a bundle is provided", func() {
				serial, issuerCN, err := pemCertIdentity(certPostBody(testCertPEM + "\n" + otherCertPEM))
				Expect(err).NotTo(HaveOccurred())
				Expect(serial.Cmp(testCertSerial)).To(Equal(0))
				Expect(issuerCN).To(Equal("test"))
			})
		})

		Describe("findInstalledCert", func() {
			It("finds the matching cert when it is the only member", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				uri, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
				Expect(uri).To(Equal(collectionURI + "/1"))
				Expect(checked).To(ConsistOf("033AF1E6A711A9A0BB2864B11D09FAE5"))
			})

			It("finds the matching cert when it is not the first member", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "0000000000000000000000000000000000000001", IssuerCN: "test"},
					collectionURI + "/2": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				_, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
				Expect(checked).To(Equal([]string{"0000000000000000000000000000000000000001", "033AF1E6A711A9A0BB2864B11D09FAE5"}))
			})

			It("returns found=false with checkedSerials when no member matches", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "0000000000000000000000000000000000000001", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				_, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse())
				Expect(checked).To(ConsistOf("0000000000000000000000000000000000000001"))
			})

			It("returns found=false with no error for an empty collection", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{}))
				DeferCleanup(server.Close)

				_, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse())
				Expect(checked).To(BeEmpty())
			})

			It("accepts colon-separated serial numbers from the BMC", func() {
				// Some BMCs return "03:3A:F1:E6:..." rather than "033AF1E6...".
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "03:3A:F1:E6:A7:11:A9:A0:BB:28:64:B1:1D:09:FA:E5", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
			})

			It("rejects a cert with matching serial but different issuer", func() {
				// Two CAs can issue certs with the same serial (RFC 5280 §4.1.2.2).
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5", IssuerCN: "other-ca"},
				}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse())
			})

			It("accepts a cert when the BMC does not populate the Issuer field (best-effort fallback)", func() {
				// When the BMC omits Issuer.CommonName we fall back to serial-only match.
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5"},
				}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
			})

			It("returns an error when the collection GET fails", func() {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/redfish/v1/" {
						_, _ = w.Write(serviceRootJSON())
						return
					}
					w.WriteHeader(http.StatusInternalServerError)
				}))
				DeferCleanup(server.Close)

				_, _, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).To(MatchError(ContainSubstring("failed to GET cert collection")))
			})

			// pagedHandler serves collection pages and members. A member value of ""
			// returns 500, "bad" a body without SerialNumber, "truncated" a body shorter
			// than its Content-Length; anything else is served as the serial.
			pagedHandler := func(pages map[string][]string, nextLinks map[string]string, members map[string]string) http.Handler {
				mux := http.NewServeMux()
				mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write(serviceRootJSON())
				})
				for pageURI, memberURIs := range pages {
					mux.HandleFunc(pageURI, func(w http.ResponseWriter, _ *http.Request) {
						list := make([]map[string]string, 0, len(memberURIs))
						for _, u := range memberURIs {
							list = append(list, map[string]string{"@odata.id": u})
						}
						page := map[string]any{"Members": list}
						if next := nextLinks[pageURI]; next != "" {
							page["Members@odata.nextLink"] = next
						}
						body, _ := json.Marshal(page)
						_, _ = w.Write(body)
					})
				}
				for uri, v := range members {
					mux.HandleFunc(uri, func(w http.ResponseWriter, _ *http.Request) {
						switch v {
						case "":
							w.WriteHeader(http.StatusInternalServerError)
						case "bad":
							_, _ = w.Write([]byte(`{}`))
						case "truncated":
							w.Header().Set("Content-Length", "1000")
							_, _ = w.Write([]byte(`{"SerialNumber":"033AF1E6A711A9A0BB2864B11D09FAE5"}`))
						default:
							body, _ := json.Marshal(map[string]string{"SerialNumber": v})
							_, _ = w.Write(body)
						}
					})
				}
				return mux
			}
			const matching = "033AF1E6A711A9A0BB2864B11D09FAE5"

			DescribeTable("keeps scanning after an unreadable member",
				func(firstMember string) {
					server := httptest.NewServer(pagedHandler(
						map[string][]string{collectionURI: {collectionURI + "/1", collectionURI + "/2"}},
						nil,
						map[string]string{collectionURI + "/1": firstMember, collectionURI + "/2": matching}))
					DeferCleanup(server.Close)

					uri, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
					Expect(err).NotTo(HaveOccurred())
					Expect(found).To(BeTrue())
					Expect(uri).To(Equal(collectionURI + "/2"))
				},
				Entry("member GET fails", ""),
				Entry("member has no SerialNumber", "bad"),
				Entry("member serial is not hex", "not-hex"),
			)

			It("returns the failures when no member matches and one was unreadable", func() {
				server := httptest.NewServer(pagedHandler(
					map[string][]string{collectionURI: {collectionURI + "/1", collectionURI + "/2"}},
					nil,
					map[string]string{collectionURI + "/1": "", collectionURI + "/2": "01"}))
				DeferCleanup(server.Close)

				_, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(found).To(BeFalse())
				Expect(checked).To(Equal([]string{"01"}))
				Expect(err).To(MatchError(ContainSubstring("failed to GET cert " + collectionURI + "/1")))
			})

			It("follows Members@odata.nextLink to later pages", func() {
				server := httptest.NewServer(pagedHandler(
					map[string][]string{collectionURI: {collectionURI + "/1"}, collectionURI + "page2": {collectionURI + "/2"}},
					map[string]string{collectionURI: collectionURI + "page2"},
					map[string]string{collectionURI + "/1": "01", collectionURI + "/2": matching}))
				DeferCleanup(server.Close)

				uri, found, checked, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeTrue())
				Expect(uri).To(Equal(collectionURI + "/2"))
				Expect(checked).To(Equal([]string{"01", matching}))
			})

			It("reports an incomplete lookup when a later page cannot be read", func() {
				inner := pagedHandler(
					map[string][]string{collectionURI: {collectionURI + "/1"}},
					map[string]string{collectionURI: collectionURI + "page2"},
					map[string]string{collectionURI + "/1": "01"})
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == collectionURI+"page2" {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					inner.ServeHTTP(w, r)
				}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(found).To(BeFalse())
				Expect(err).To(MatchError(ContainSubstring("failed to GET cert collection")))
			})

			It("does not loop on a nextLink cycle", func() {
				server := httptest.NewServer(pagedHandler(
					map[string][]string{collectionURI: {collectionURI + "/1"}},
					map[string]string{collectionURI: collectionURI},
					map[string]string{collectionURI + "/1": "01"}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(err).NotTo(HaveOccurred())
				Expect(found).To(BeFalse())
			})

			It("does not accept a member whose body was truncated", func() {
				server := httptest.NewServer(pagedHandler(
					map[string][]string{collectionURI: {collectionURI + "/1"}},
					nil,
					map[string]string{collectionURI + "/1": "truncated"}))
				DeferCleanup(server.Close)

				_, found, _, err := findInstalledCert(newTestGofish(server), collectionURI, testCertSerial, "test")
				Expect(found).To(BeFalse())
				Expect(err).To(HaveOccurred())
			})
		})

		Describe("handlePostErrors", func() {
			It("resolves BIOS036 when the installed cert serial and issuer match and returns nil", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/3": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				attrs := schemas.SettingsAttributes{postKey: certPostBody(testCertPEM)}
				results := map[string]ApplyResult{
					postKey: {URI: collectionURI, IsPost: true, RedfishError: bios036Error()},
				}
				applyErr := fmt.Errorf("failed to POST attribute %s to URL %s: 422 error", postKey, collectionURI)

				err := dell.handlePostErrors(context.Background(), newTestGofish(server), attrs, results, applyErr)
				Expect(err).NotTo(HaveOccurred())
				Expect(results[postKey].RedfishError).To(BeZero())
				Expect(results[postKey].URI).To(Equal(collectionURI + "/3"))
			})

			It("returns an enriched error including serial and issuer detail when the installed cert does not match", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/1": {SerialNumber: "0000000000000000000000000000000000000001", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				attrs := schemas.SettingsAttributes{postKey: certPostBody(testCertPEM)}
				results := map[string]ApplyResult{
					postKey: {URI: collectionURI, IsPost: true, RedfishError: bios036Error()},
				}
				applyErr := fmt.Errorf("failed to POST attribute %s to URL %s: 422 error", postKey, collectionURI)

				err := dell.handlePostErrors(context.Background(), newTestGofish(server), attrs, results, applyErr)
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(ContainSubstring(testCertSerial.Text(16))))
				Expect(err).To(MatchError(ContainSubstring("0000000000000000000000000000000000000001")))
				Expect(err).To(MatchError(ContainSubstring("test")))
			})

			It("keeps BIOS036 and reports the failure when the installed certs cannot be read", func() {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/redfish/v1/" {
						_, _ = w.Write(serviceRootJSON())
						return
					}
					w.WriteHeader(http.StatusInternalServerError)
				}))
				DeferCleanup(server.Close)

				attrs := schemas.SettingsAttributes{postKey: certPostBody(testCertPEM)}
				results := map[string]ApplyResult{
					postKey: {URI: collectionURI, IsPost: true, RedfishError: bios036Error()},
				}
				applyErr := fmt.Errorf("failed to POST attribute %s to URL %s: 422 error", postKey, collectionURI)

				err := dell.handlePostErrors(context.Background(), newTestGofish(server), attrs, results, applyErr)
				Expect(err).To(MatchError(ContainSubstring("could not verify installed certs")))
				Expect(err).To(MatchError(ContainSubstring("failed to GET cert collection")))
				var redfishErr *schemas.Error
				Expect(errors.As(err, &redfishErr)).To(BeTrue(), "original BIOS036 error must stay in the chain")
			})

			It("preserves unrelated PATCH errors when a POST is resolved", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{
					collectionURI + "/3": {SerialNumber: "033AF1E6A711A9A0BB2864B11D09FAE5", IssuerCN: "test"},
				}))
				DeferCleanup(server.Close)

				const patchKey = "PATCH /redfish/v1/Managers/iDRAC.Embedded.1/Attributes"
				attrs := schemas.SettingsAttributes{
					postKey:  certPostBody(testCertPEM),
					patchKey: `{"key":"value"}`,
				}
				// PATCH failures have no results entry — they only appear in applyErr.
				results := map[string]ApplyResult{
					postKey: {URI: collectionURI, IsPost: true, RedfishError: bios036Error()},
				}
				patchErr := fmt.Errorf("failed to POST attribute %s to URL %s: 500 error", patchKey, patchKey)
				postErr := fmt.Errorf("failed to POST attribute %s to URL %s: 422 error", postKey, collectionURI)
				applyErr := errors.Join(postErr, patchErr)

				err := dell.handlePostErrors(context.Background(), newTestGofish(server), attrs, results, applyErr)
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(ContainSubstring(patchKey)),
					"PATCH error must be preserved after POST is resolved")
				Expect(err).NotTo(MatchError(ContainSubstring(postKey)),
					"resolved POST error must be removed")
			})

			It("passes through a non-BIOS036 POST error unchanged", func() {
				server := httptest.NewServer(certCollectionHandler(map[string]certMember{}))
				DeferCleanup(server.Close)

				body := []byte(`{"error":{"@Message.ExtendedInfo":[{"MessageId":"IDRAC.2.9.SYS099","Message":"Some other error."}]}}`)
				gofishErr := schemas.ConstructError(400, body)
				var redfishErr *schemas.Error
				errors.As(gofishErr, &redfishErr)

				attrs := schemas.SettingsAttributes{postKey: certPostBody(testCertPEM)}
				results := map[string]ApplyResult{
					postKey: {URI: collectionURI, IsPost: true, RedfishError: redfishErr},
				}
				applyErr := fmt.Errorf("failed to POST attribute %s: 400 error", postKey)

				err := dell.handlePostErrors(context.Background(), newTestGofish(server), attrs, results, applyErr)
				Expect(err).To(HaveOccurred())
				Expect(err).To(MatchError(applyErr))
			})

			It("returns nil when no results have a RedfishError", func() {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = w.Write(serviceRootJSON())
				}))
				DeferCleanup(server.Close)

				results := map[string]ApplyResult{
					postKey: {URI: collectionURI + "/3", IsPost: true},
				}
				err := dell.handlePostErrors(context.Background(), newTestGofish(server), nil, results, nil)
				Expect(err).NotTo(HaveOccurred())
			})
		})
	})
})
