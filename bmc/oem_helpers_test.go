// SPDX-FileCopyrightText: 2026 Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/stmcginnis/gofish"
	"github.com/stmcginnis/gofish/schemas"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// updateServiceWithETag returns a minimal UpdateService JSON body that includes
// an @odata.etag field, mirroring Dell iDRAC v1_15_0+ behaviour.
func updateServiceWithETag(etag string) []byte {
	body := map[string]any{
		"@odata.type":    "#UpdateService.v1_15_0.UpdateService",
		"@odata.id":      "/redfish/v1/UpdateService",
		"@odata.etag":    etag,
		"Id":             "UpdateService",
		"Name":           "Update Service",
		"ServiceEnabled": true,
		"Actions": map[string]any{
			"#UpdateService.SimpleUpdate": map[string]any{
				"target": "/redfish/v1/UpdateService/Actions/SimpleUpdate",
			},
		},
	}
	b, _ := json.Marshal(body)
	return b
}

var _ = Describe("upgradeVersion ETag handling", func() {
	// Regression test for: Dell iDRAC v1_15_0+ includes @odata.etag on the
	// UpdateService resource. gofish's Entity.PostWithResponse automatically
	// sends that ETag as If-Match on any POST. SimpleUpdate is an action
	// endpoint — it does not accept If-Match — so the BMC returns 412.
	// Fix: call DisableEtagMatch(true) on the UpdateService entity before posting.
	Describe("SimpleUpdate action POST", func() {
		It("must NOT send If-Match even when UpdateService carries @odata.etag", func() {
			const etag = `W/"gen-1"`
			var capturedIfMatch string

			// Minimal Redfish server: serves the service root, UpdateService
			// (with @odata.etag), and the SimpleUpdate action endpoint.
			mux := http.NewServeMux()

			mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
				root := map[string]any{
					"@odata.id":      "/redfish/v1/",
					"Id":             "ServiceRoot",
					"RedfishVersion": "1.0.0",
					"UpdateService":  map[string]string{"@odata.id": "/redfish/v1/UpdateService"},
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(root)
			})

			mux.HandleFunc("/redfish/v1/UpdateService", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(updateServiceWithETag(etag))
			})

			mux.HandleFunc("/redfish/v1/UpdateService/Actions/SimpleUpdate", func(w http.ResponseWriter, r *http.Request) {
				// Capture the If-Match header so the test can assert it is absent.
				capturedIfMatch = r.Header.Get("If-Match")

				// Mirror real iDRAC: reject If-Match on action POSTs with 412.
				if capturedIfMatch != "" {
					w.WriteHeader(http.StatusPreconditionFailed)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"error": map[string]any{
							"code":    "Base.1.18.PreconditionFailed",
							"message": "The ETag supplied did not match the ETag required to change this resource.",
						},
					})
					return
				}
				w.Header().Set("Location", "/redfish/v1/TaskService/Tasks/1")
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"status":"Accepted"}`))
			})

			server := httptest.NewServer(mux)
			DeferCleanup(server.Close)

			client, err := gofish.ConnectContext(context.Background(), gofish.ClientConfig{
				Endpoint:   server.URL,
				Username:   "admin",
				Password:   "admin",
				BasicAuth:  true,
				HTTPClient: server.Client(),
			})
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(client.Logout)

			base := &RedfishBaseBMC{client: client}
			params := &schemas.UpdateServiceSimpleUpdateParameters{
				ImageURI: "http://example.com/bios.bin",
			}

			// Use the local (generic) request body builder — vendor doesn't
			// matter here; we are testing the shared upgradeVersion path.
			taskURI, isFatal, err := upgradeVersion(
				context.Background(),
				base,
				params,
				localBuildBiosRequestBody,
				localExtractTaskMonitorURI,
			)

			// The upgrade must succeed — no 412.
			Expect(err).NotTo(HaveOccurred(), "upgrade failed; If-Match header may have been sent")
			Expect(isFatal).To(BeFalse())
			Expect(taskURI).To(Equal("/redfish/v1/TaskService/Tasks/1"))

			// Explicitly assert that no If-Match header was sent.
			Expect(capturedIfMatch).To(BeEmpty(),
				"If-Match header must not be sent to a SimpleUpdate action endpoint")
		})
	})
})

func connectOEMHelperTestClient(server *httptest.Server) *gofish.APIClient {
	client, err := gofish.ConnectContext(context.Background(), gofish.ClientConfig{
		Endpoint:   server.URL,
		Username:   "admin",
		Password:   "admin",
		BasicAuth:  true,
		HTTPClient: server.Client(),
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(client.Logout)
	return client
}

var _ = Describe("httpBasedUpdateBMCAttributes apply time", func() {
	It("rejects non-immediate apply times", func() {
		results, err := httpBasedUpdateBMCAttributes(nil, schemas.SettingsAttributes{}, schemas.OnResetSettingsApplyTime)

		Expect(err).To(MatchError("does not support scheduled apply time for BMC attributes"))
		Expect(results).To(BeNil())
	})
})

var _ = Describe("httpBasedUpdateBMCAttributes POST", func() {
	It("fetches the ETag for a POST-created resource from its Location", func() {
		mux := http.NewServeMux()
		var postMethod, resourceMethod string
		mux.HandleFunc("/redfish/v1/Actions/Import", func(w http.ResponseWriter, r *http.Request) {
			postMethod = r.Method
			w.Header().Set("Location", "/redfish/v1/Resources/1")
			w.WriteHeader(http.StatusCreated)
		})
		mux.HandleFunc("/redfish/v1/Resources/1", func(w http.ResponseWriter, r *http.Request) {
			resourceMethod = r.Method
			w.Header().Set("ETag", `W/"resource-1"`)
			w.WriteHeader(http.StatusOK)
		})
		mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"@odata.id": "/redfish/v1/",
				"Id":        "ServiceRoot",
			})
		})
		server := httptest.NewServer(mux)
		DeferCleanup(server.Close)

		results, err := httpBasedUpdateBMCAttributes(
			connectOEMHelperTestClient(server),
			schemas.SettingsAttributes{
				"POST /redfish/v1/Actions/Import": `{"Name":"server"}`,
			},
			schemas.ImmediateSettingsApplyTime,
		)

		Expect(err).NotTo(HaveOccurred())
		Expect(postMethod).To(Equal(http.MethodPost))
		Expect(resourceMethod).To(Equal(http.MethodGet))
		Expect(results).To(HaveKeyWithValue("POST /redfish/v1/Actions/Import", ApplyResult{
			URI:    "/redfish/v1/Resources/1",
			ETag:   `W/"resource-1"`,
			IsPost: true,
		}))
	})
})

var _ = Describe("MULTISTEP settings", func() {
	const (
		targetURI = "/redfish/v1/Managers/1/Profiles/fixed"
		createURI = "/redfish/v1/Oem/Profiles/Create"
		key       = MultiStepMethod + " profile-42"
		payload   = `{
			"verify": {"method": "GET", "uri": "` + targetURI + `", "expected": {"Settings": {"Name": "desired", "Enabled": true}}},
			"steps": [
				{"when": "NotFound", "method": "POST", "uri": "` + createURI + `", "body": {"Id": "42", "Settings": {"Name": "desired", "Enabled": true}}},
				{"when": "Different", "method": "PATCH", "uri": "` + targetURI + `", "body": {"Settings": {"Name": "desired", "Enabled": true}}}
			]
		}`
	)
	var (
		client       schemas.Client
		current      map[string]any
		requests     []string
		getStatus    int
		writeStatus  int
		ignoreWrite  bool
		errorPayload bool
		etag         string
	)

	BeforeEach(func() {
		current = map[string]any{"Id": "42", "Settings": map[string]any{"Name": "old"}, "Unmanaged": "keep"}
		requests = nil
		getStatus, writeStatus = http.StatusOK, http.StatusNoContent
		ignoreWrite, errorPayload = false, false
		etag = `W/"before"`
		mux := http.NewServeMux()
		write := func(w http.ResponseWriter, r *http.Request) {
			requests = append(requests, r.Method+" "+r.URL.Path)
			var body map[string]any
			Expect(json.NewDecoder(r.Body).Decode(&body)).To(Succeed())
			if r.Method == http.MethodPatch {
				Expect(r.Header.Get("If-Match")).To(Equal(`W/"before"`))
				Expect(body).NotTo(HaveKey("Id"))
			} else {
				Expect(body).To(HaveKeyWithValue("Id", "42"))
			}
			if !ignoreWrite && writeStatus < 300 && !errorPayload {
				if current == nil {
					current = map[string]any{"Id": body["Id"]}
				}
				current["Settings"] = body["Settings"]
				etag = `W/"after"`
			}
			if errorPayload {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"error":{"code":"Base.PropertyUnknown","message":"Unknown property"}}`))
			} else if writeStatus >= 300 {
				w.WriteHeader(writeStatus)
				_, _ = w.Write([]byte(`{"error":{"code":"Base.PreconditionFailed","message":"Write rejected"}}`))
			} else {
				w.Header().Set("Location", "/redfish/v1/TaskService/Tasks/not-the-result")
				w.WriteHeader(writeStatus)
			}
		}
		mux.HandleFunc(createURI, write)
		mux.HandleFunc(targetURI, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				write(w, r)
				return
			}
			requests = append(requests, r.Method+" "+r.URL.Path)
			if current == nil || getStatus != http.StatusOK {
				status := getStatus
				if current == nil {
					status = http.StatusNotFound
				}
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":{"code":"Base.ReadFailed","message":"Read failed"}}`))
				return
			}
			w.Header().Set("ETag", etag)
			_ = json.NewEncoder(w).Encode(current)
		})
		mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"@odata.id":"/redfish/v1/","Id":"ServiceRoot"}`))
		})
		server := httptest.NewServer(mux)
		DeferCleanup(server.Close)
		client = connectOEMHelperTestClient(server)
	})

	apply := func() (map[string]ApplyResult, error) {
		return httpBasedUpdateBMCAttributes(client, schemas.SettingsAttributes{key: payload}, schemas.ImmediateSettingsApplyTime)
	}

	It("runs the NotFound POST step when the verify target is missing, verifies it, then becomes a no-op", func() {
		current = nil
		writeStatus = http.StatusCreated
		values, err := httpBasedGetBMCSettingAttribute(client, map[string]string{key: payload})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(HaveKeyWithValue(key, ""))
		requests = nil
		results, err := apply()
		Expect(err).NotTo(HaveOccurred())
		Expect(requests).To(Equal([]string{"GET " + targetURI, "POST " + createURI, "GET " + targetURI}))
		Expect(results).To(HaveKeyWithValue(key, ApplyResult{URI: targetURI, ETag: `W/"after"`, IsMultiStep: true}))

		requests = nil
		_, err = apply()
		Expect(err).NotTo(HaveOccurred())
		Expect(requests).To(Equal([]string{"GET " + targetURI}))
		values, err = httpBasedGetBMCSettingAttribute(client, map[string]string{key: payload})
		Expect(err).NotTo(HaveOccurred())
		Expect(values).To(HaveKeyWithValue(key, payload))
	})

	It("runs the Different PATCH step with If-Match on drift, retaining unmanaged fields", func() {
		values, err := httpBasedGetBMCSettingAttribute(client, map[string]string{key: payload})
		Expect(err).NotTo(HaveOccurred())
		Expect(values[key]).NotTo(Equal(payload))
		requests = nil
		results, err := apply()
		Expect(err).NotTo(HaveOccurred())
		Expect(requests).To(Equal([]string{"GET " + targetURI, "PATCH " + targetURI, "GET " + targetURI}))
		Expect(current).To(HaveKeyWithValue("Unmanaged", "keep"))
		Expect(results).To(HaveKeyWithValue(key, ApplyResult{URI: targetURI, ETag: `W/"after"`, IsMultiStep: true}))

		requests = nil
		_, err = apply()
		Expect(err).NotTo(HaveOccurred())
		Expect(requests).To(Equal([]string{"GET " + targetURI}))
	})

	DescribeTable("does not write after a GET failure",
		func(status int) {
			getStatus = status
			_, err := apply()
			Expect(err).To(HaveOccurred())
			Expect(requests).To(Equal([]string{"GET " + targetURI}))
		},
		Entry("unauthorized", http.StatusUnauthorized),
		Entry("server error", http.StatusInternalServerError),
	)

	It("surfaces a rejected PATCH without falling back to POST or DELETE", func() {
		writeStatus = http.StatusPreconditionFailed
		results, err := apply()
		Expect(err).To(HaveOccurred())
		Expect(results).NotTo(HaveKey(key))
		Expect(requests).To(Equal([]string{"GET " + targetURI, "PATCH " + targetURI}))
	})

	It("rejects a successful HTTP response when the resulting resource still differs", func() {
		ignoreWrite = true
		results, err := apply()
		Expect(err).To(MatchError(ContainSubstring("does not match verify.expected")))
		Expect(results).NotTo(HaveKey(key))
	})

	It("surfaces a Redfish error payload even with HTTP 200", func() {
		errorPayload = true
		results, err := apply()
		Expect(err).To(MatchError(ContainSubstring("error payload")))
		Expect(results).NotTo(HaveKey(key))
	})

	DescribeTable("rejects invalid configuration before requesting the target",
		func(name, value string) {
			_, err := httpBasedGetBMCSettingAttribute(client, map[string]string{MultiStepMethod + " " + name: value})
			Expect(err).To(HaveOccurred())
			Expect(requests).To(BeEmpty())
		},
		Entry("URI used as name", targetURI, payload),
		Entry("unknown option", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[],"typo":true}`),
		Entry("non-GET verify", "profile", `{"verify":{"method":"POST","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/a","body":{"x":1}}]}`),
		Entry("empty expected", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/a","body":{"x":1}}]}`),
		Entry("missing PATCH step", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}}]}`),
		Entry("duplicate condition", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}},{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}}]}`),
		Entry("unsupported method", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"DELETE","uri":"/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/a","body":{"x":1}}]}`),
		Entry("PATCH to another URI", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/b","body":{"x":1}}]}`),
		Entry("external POST URI", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"https://other.example/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/a","body":{"x":1}}]}`),
		Entry("query in verify URI", "profile", `{"verify":{"method":"GET","uri":"/a?id=1","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{"x":1}},{"when":"Different","method":"PATCH","uri":"/a?id=1","body":{"x":1}}]}`),
		Entry("empty body", "profile", `{"verify":{"method":"GET","uri":"/a","expected":{"x":1}},"steps":[{"when":"NotFound","method":"POST","uri":"/c","body":{}},{"when":"Different","method":"PATCH","uri":"/a","body":{"x":1}}]}`),
		Entry("multiple objects", "profile", payload+` {}`),
	)
})

var _ = Describe("isSubMap", func() {
	It("returns true when sub is an exact match", func() {
		main := map[string]any{"a": "1", "b": "2"}
		sub := map[string]any{"a": "1", "b": "2"}
		Expect(isSubMap(main, sub)).To(BeTrue())
	})

	It("returns true when sub is a strict subset of main (extra keys in main ignored)", func() {
		main := map[string]any{"a": "1", "b": "2", "c": "3"}
		sub := map[string]any{"a": "1"}
		Expect(isSubMap(main, sub)).To(BeTrue())
	})

	It("returns false when a sub key is missing from main", func() {
		main := map[string]any{"a": "1"}
		sub := map[string]any{"a": "1", "b": "2"}
		Expect(isSubMap(main, sub)).To(BeFalse())
	})

	It("returns false when a value differs", func() {
		main := map[string]any{"a": "1"}
		sub := map[string]any{"a": "2"}
		Expect(isSubMap(main, sub)).To(BeFalse())
	})

	It("recurses into nested maps and ignores extra keys", func() {
		main := map[string]any{
			"LDAP": map[string]any{
				"ServiceEnabled": true,
				"Authentication": map[string]any{"AuthenticationType": "UsernameAndPassword"},
			},
		}
		sub := map[string]any{
			"LDAP": map[string]any{
				"ServiceEnabled": true,
			},
		}
		Expect(isSubMap(main, sub)).To(BeTrue())
	})

	It("returns true when desired array is a prefix of the actual padded array (Lenovo XCC ServiceAddresses)", func() {
		// Lenovo XCC pads ServiceAddresses to a fixed length with empty strings on GET
		// but rejects empty strings on PATCH — so desired has 1 element, actual has 4.
		main := map[string]any{
			"LDAP": map[string]any{
				"ServiceAddresses": []any{"ldap.example.com:636", "", "", ""},
			},
		}
		sub := map[string]any{
			"LDAP": map[string]any{
				"ServiceAddresses": []any{"ldap.example.com:636"},
			},
		}
		Expect(isSubMap(main, sub)).To(BeTrue())
	})

	It("returns false when desired array element differs from actual at same index", func() {
		main := map[string]any{
			"ServiceAddresses": []any{"ldap-other.example.com:636", "", "", ""},
		}
		sub := map[string]any{
			"ServiceAddresses": []any{"ldap.example.com:636"},
		}
		Expect(isSubMap(main, sub)).To(BeFalse())
	})

	It("returns false when actual array is shorter than desired array", func() {
		main := map[string]any{
			"ServiceAddresses": []any{"ldap.example.com:636"},
		}
		sub := map[string]any{
			"ServiceAddresses": []any{"ldap.example.com:636", "ldap2.example.com:636"},
		}
		Expect(isSubMap(main, sub)).To(BeFalse())
	})

	It("returns false when actual array has non-empty extra entries beyond the desired prefix", func() {
		// Extra non-empty entries must not be silently accepted as padding.
		main := map[string]any{
			"ServiceAddresses": []any{"ldap.example.com:636", "ldap2.example.com:636"},
		}
		sub := map[string]any{
			"ServiceAddresses": []any{"ldap.example.com:636"},
		}
		Expect(isSubMap(main, sub)).To(BeFalse())
	})
})
