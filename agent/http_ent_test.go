//go:build consulent

package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/NYTimes/gziphandler"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/acl/resolver"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
)

func TestParseEntMeta(t *testing.T) {
	tt := []struct {
		name            string
		header          map[string][]string
		url             string
		expectNS        string
		expectPartition string
	}{

		{
			name:     "namespaces/prefer ns query param over header",
			header:   map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:      "localhost:8500/v1/session/create?ns=ops",
			expectNS: "ops",
		},
		{
			name:     "namespaces/prefer namespace query param over header",
			header:   map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:      "localhost:8500/v1/session/create?namespace=ops",
			expectNS: "ops",
		},
		{
			name:     "namespaces/use header if no query param",
			header:   map[string][]string{"X-Consul-Namespace": {"eng"}},
			url:      "localhost:8500/v1/session/create",
			expectNS: "eng",
		},
		{
			name:     "namespaces/use none if neither are present",
			header:   map[string][]string{"foo": {"bar"}},
			url:      "localhost:8500/v1/session/create",
			expectNS: "",
		},
		{
			name:            "partitions/prefer ap query param over header",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create?ap=team_b",
			expectPartition: "team_b",
		},
		{
			name:            "partitions/prefer partition query param over header",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create?partition=team_b",
			expectPartition: "team_b",
		},
		{
			name:            "partitions/use header if no query param",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "team_a",
		},
		{
			name:            "partitions/use none if neither are present",
			header:          map[string][]string{"foo": {"bar"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "",
		},
	}

	for _, tc := range tt {
		srv := HTTPHandlers{}

		url, err := url.Parse(tc.url)
		if err != nil {
			t.Fatalf("failed to parse test url")
		}
		req := http.Request{
			URL:    url,
			Header: tc.header,
		}
		meta := acl.EnterpriseMeta{}

		srv.parseEntMeta(&req, &meta)

		if meta.Namespace != tc.expectNS {
			t.Fatalf("bad namespace, expected %s, got %s", tc.expectNS, meta.Namespace)
		}

		if meta.Partition != tc.expectPartition {
			t.Fatalf("bad namespace, expected %s, got %s", tc.expectPartition, meta.Partition)
		}
	}
}

func TestGetEntPartition(t *testing.T) {
	tt := []struct {
		name            string
		header          map[string][]string
		url             string
		expectPartition string
	}{
		{
			name:            "partitions/prefer query param over header",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create?partition=team_b",
			expectPartition: "team_b",
		},
		{
			name:            "partitions/use header if no query param",
			header:          map[string][]string{"X-Consul-Partition": {"team_a"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "team_a",
		},
		{
			name:            "partitions/use none if neither are present",
			header:          map[string][]string{"foo": {"bar"}},
			url:             "localhost:8500/v1/session/create",
			expectPartition: "",
		},
	}

	for _, tc := range tt {
		srv := HTTPHandlers{}
		url, err := url.Parse(tc.url)
		if err != nil {
			t.Fatalf("failed to parse test url")
		}

		partition := srv.getEntPartition(&http.Request{
			URL:    url,
			Header: tc.header,
		})
		require.Equal(t, tc.expectPartition, partition)
	}
}

// TestWebUIEntEnv is more-or-less a copy of TestEnableWebUI but just
// validates that the plumbing worked for setting the enterprise-only ENV
// variables in the UI.
func TestWebUIEntEnv(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, `
		ui_config {
			enabled = true
		}
	`)
	defer a.Shutdown()

	req, _ := http.NewRequest("GET", "/ui/", nil)
	resp := httptest.NewRecorder()
	a.srv.handler().ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code)

	require.Contains(t, resp.Body.String(), `"NamespacesEnabled": true`)
	require.Contains(t, resp.Body.String(), `"PartitionsEnabled": true`)
}

func Test_isMachineEndpoint(t *testing.T) {
	tt := []struct {
		url string
		is  bool
	}{

		{
			url: "http://localhost:8500/v1/session/create?ns=ops",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create",
			is:  false,
		},
		{
			url: "http://localhost:8500/v1/session/create?garbage=/status",
			is:  false,
		},
		{
			url: "localhost:8500/v1/status/leader",
			is:  false, // invalid URL because missing scheme (http://), but will be unsafely parsed by url.Parse
		},
		{
			url: "http://localhost:8500/v1/status/peers",
			is:  true,
		},
		{
			url: "http://localhost:8500/v1/status/leader",
			is:  true,
		},
		{
			url: "http://localhost:8500/v1/acl/replication",
			is:  true,
		},
	}

	for _, tc := range tt {
		check := isMachineEndpoint(tc.url)
		if tc.is {
			require.True(t, check, tc.url)
		} else {
			require.False(t, check, tc.url)
		}
	}
}

func TestHTTPHandlers_AuditReq_LogHeaderExtraction(t *testing.T) {
	// we are duplicating entries to account for potential
	// casing differences seeing as HTTP headers are
	// supposed to be treated in a case insensitive manner
	headers := map[string]string{
		"Forwarded":         "Forwarded",
		"forwarded":         "Forwarded",
		"Via":               "Via",
		"via":               "Via",
		"X-Forwarded-For":   "X-Forwarded-For",
		"x-forwarded-for":   "X-Forwarded-For",
		"X-Forwarded-Host":  "X-Forwarded-Host",
		"x-forwarded-host":  "X-Forwarded-Host",
		"X-Forwarded-Proto": "X-Forwarded-Proto",
		"x-forwarded-proto": "X-Forwarded-Proto",
	}

	for hdr, canonical := range headers {
		t.Run(hdr, func(t *testing.T) {
			auditFile := filepath.Join(t.TempDir(), "audit.json")

			logger := hclog.NewInterceptLogger(nil)

			eveCfg := event.Config{
				Log: logger,
				AuditConfig: event.AuditConfig{
					Log:     logger,
					Enabled: true,
					Sinks: []event.AuditSink{
						{
							Name:              "test",
							Type:              event.FileSink,
							Format:            event.JSONSinkFormat,
							Path:              auditFile,
							DeliveryGuarantee: event.BestEffortDeliveryGuarantee,
						},
					},
				},
			}

			eventer, err := event.NewEventer(eveCfg)
			require.NoError(t, err)

			m := &delegateMock{}
			m.On("ResolveTokenAndDefaultMeta", "test-token", (*acl.EnterpriseMeta)(nil), (*acl.AuthorizerContext)(nil)).
				Once().
				Return(resolver.Result{
					ACLIdentity: structs.ACLIdentity(&structs.ACLToken{
						AccessorID: "bbf15964-b7ad-4f81-bdfe-9765c0cf8d06",
						SecretID:   "20a5cf51-f36e-42bf-8ff6-6157cbfd5bd1",
					}),
				}, nil)

			// this should be enough for this tests purposes. We dont actually need
			// a fully functioning agent.
			handlers := HTTPHandlers{
				agent: &Agent{
					logger:   logger,
					delegate: m,
					enterpriseAgent: enterpriseAgent{
						eventer: eventer,
					},
				},
			}

			req, err := http.NewRequest("GET", "/foo", nil)
			require.NoError(t, err)
			req.Header.Add(hdr, "test")
			req.Header.Add("X-Consul-Token", "test-token")

			payload := handlers.auditReq(req)
			auditPayload, correctType := payload.(event.AuditPayload)
			require.True(t, correctType)
			require.NotNil(t, auditPayload.Request)
			require.Contains(t, auditPayload.Request.Headers, canonical)
			require.Equal(t, []string{"test"}, auditPayload.Request.Headers[canonical])
		})
	}
}

func TestHTTPHandlers_GetAuditAuth(t *testing.T) {
	type testCase struct {
		name     string
		identity structs.ACLIdentity
		expected event.Auth
	}

	run := func(t *testing.T, tc testCase) {

		d := &delegateMock{}
		d.On("ResolveTokenAndDefaultMeta", "the-token", (*acl.EnterpriseMeta)(nil), (*acl.AuthorizerContext)(nil)).
			Once().
			Return(resolver.Result{ACLIdentity: tc.identity}, nil)
		h := HTTPHandlers{
			agent: &Agent{
				logger:   hclog.NewInterceptLogger(nil),
				delegate: d,
			},
		}

		auth := h.getAuditAuth("the-token")
		require.Equal(t, tc.expected, auth)
	}

	var testCases = []testCase{
		{
			name: "ACL token",
			identity: &structs.ACLToken{
				AccessorID:  "the-accessor-id",
				Description: "the-why",
			},
			expected: event.Auth{AccessorID: "the-accessor-id", Description: "the-why"},
		},
		{
			name:     "MSP token",
			identity: &structs.MSPTokenIdentity{},
			expected: event.Auth{Description: "Managed Service Provider Token"},
		},
		{
			name:     "agent recovery token",
			identity: &structs.AgentRecoveryTokenIdentity{},
			expected: event.Auth{Description: "Agent Recovery Token"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

// Test that CompositeResponseWriter correctly implements the http.Flusher interface.
// This is used by some endpoints like /agent/monitor to stream data to clients.
func TestCompositeResponseWriter(t *testing.T) {
	mockResp := mockResponseWriter{}
	var writer http.ResponseWriter = &CompositeResponseWriter{
		responseWriters: []http.ResponseWriter{&mockResp},
	}

	flusher, ok := writer.(http.Flusher)
	require.True(t, ok, "does implement http.Flusher interface")
	flusher.Flush()
	require.True(t, mockResp.flushCalled, "underlying Flush() method wasn't called")
}

type mockResponseWriter struct {
	// flushCalled will be set to true if the Flush() method is called.
	flushCalled  bool
	byteCaptured []byte
}

func (t *mockResponseWriter) ToBytes() []byte {
	return t.byteCaptured
}

func (t *mockResponseWriter) Flush() {
	t.flushCalled = true
}

func (t *mockResponseWriter) Header() http.Header {
	return http.Header{}
}

func (t *mockResponseWriter) Write(resp []byte) (int, error) {
	t.byteCaptured = append(t.byteCaptured, resp...)
	return 0, nil
}

func (t *mockResponseWriter) WriteHeader(statusCode int) {
	return
}

func mockLicenseManager(t *testing.T) *licensemanager.LicenseManager {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	now := time.Now()

	licenseId, _ := uuid.GenerateUUID()
	customerId, _ := uuid.GenerateUUID()

	withoutNamespaces := &licensing.License{
		LicenseID:      licenseId,
		CustomerID:     customerId,
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(30 * time.Minute),
		Product:        "consul",
		InstallationID: "*",
		Flags: map[string]interface{}{
			"modules": []string{
				"global-visibility-routing-scale",
			},
			"features": map[string]interface{}{
				"add": []string{
					"Audit Logging",
				},
			},
		},
	}
	withoutNamespacesSigned, err := withoutNamespaces.SignedString(privateKey)
	require.NoError(t, err)

	licenseConfig := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		AdditionalPublicKey:     publicKey,
	}

	mgr, err := licensemanager.New(hclog.NewNullLogger(), &licenseConfig)
	require.NoError(t, err)
	_, err = mgr.Configure(withoutNamespacesSigned, nil, nil)
	require.NoError(t, err)

	return mgr
}

func TestHTTPHandlers_AuditLogs_HumanReadable(t *testing.T) {
	auditFile := filepath.Join(t.TempDir(), "audit.jsonContent")

	logger := hclog.NewInterceptLogger(nil)

	eveCfg := event.Config{
		Log: logger,
		AuditConfig: event.AuditConfig{
			Log:     logger,
			Enabled: true,
			Sinks: []event.AuditSink{
				{
					Name:              "test",
					Type:              event.FileSink,
					Format:            event.JSONSinkFormat,
					Path:              auditFile,
					DeliveryGuarantee: event.BestEffortDeliveryGuarantee,
				},
			},
		},
	}

	eventer, err := event.NewEventer(eveCfg)
	require.NoError(t, err)

	m := &delegateMock{}
	m.On("ResolveTokenAndDefaultMeta", "", (*acl.EnterpriseMeta)(nil), (*acl.AuthorizerContext)(nil)).
		Once().
		Return(resolver.Result{
			ACLIdentity: structs.ACLIdentity(&structs.ACLToken{
				AccessorID: "bbf15964-b7ad-4f81-bdfe-9765c0cf8d06",
				SecretID:   "20a5cf51-f36e-42bf-8ff6-6157cbfd5bd1",
			}),
		}, nil)

	// this should be enough for this tests purposes. We dont actually need
	// a fully functioning agent.
	handlers := HTTPHandlers{
		agent: &Agent{
			logger:   logger,
			delegate: m,
			enterpriseAgent: enterpriseAgent{
				eventer: eventer,
			},
			config: &config.RuntimeConfig{
				EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
					AuditEnabled: true,
				},
			},
			baseDeps: BaseDeps{
				Deps: consul.Deps{
					EnterpriseDeps: consul.EnterpriseDeps{
						LicenseManager: mockLicenseManager(t),
					},
				},
			},
		},
	}

	w := &mockResponseWriter{}
	r := httptest.NewRequest("GET", "/v1/operator/autopilot/health", nil)
	gw := &gziphandler.GzipResponseWriter{
		ResponseWriter: w,
	}

	var jsonContent string
	handler := func(w http.ResponseWriter, r *http.Request) {
		// set status code to 429 to trigger the audit log
		w.WriteHeader(http.StatusTooManyRequests)
		// write a big jsonContent response to trigger the gzip handler more than gziphandler.DefaultMinSize. i.e. 1400 bytes
		// 14 bytes json
		jsonElement := `{"foo": "bar"}`
		jsonContent = "["
		listSize := 100
		for i := 0; i < listSize; i++ {
			jsonContent = jsonContent + jsonElement
			if i < (listSize - 1) {
				jsonContent = jsonContent + ","
			}
		}
		jsonContent = jsonContent + "]"
		w.Write([]byte(jsonContent))
	}

	// calling the handler, which will trigger the audit log
	handlers.enterpriseRequest(gw, r, handler)

	gw.Close()

	// sleep for a second to allow the audit log to be written
	time.Sleep(1 * time.Second)

	isASCII := func(s string) bool {
		for i := 0; i < len(s); i++ {
			if s[i] > unicode.MaxASCII {
				return false
			}
		}
		return true
	}

	// Checking audit log file
	auditFileContent, err := os.ReadFile(auditFile)
	require.NoError(t, err)
	bytesJsonContent, err := json.Marshal(jsonContent)
	require.NoError(t, err)
	require.Contains(t, string(auditFileContent), string(bytesJsonContent))
	for _, line := range string(auditFileContent) {
		require.True(t, isASCII(string(line)), "audit log shall only contain the ASCII characters")
	}

	// Checking http response should be gzipped
	result := w.ToBytes()
	var hasOnlyASCII bool
	hasOnlyASCII = true
	for _, line := range string(result) {
		hasOnlyASCII = hasOnlyASCII && isASCII(string(line))
	}

	require.False(t, hasOnlyASCII, "expecting the zip encoded response for body greater than 1044 bytes")
}

func TestHTTPHandlers_AuditLogs_OnlyOneEntryForStreamEndpoint(t *testing.T) {
	auditFile := filepath.Join(t.TempDir(), "audit.jsonContent")

	logger := hclog.NewInterceptLogger(nil)

	eveCfg := event.Config{
		Log: logger,
		AuditConfig: event.AuditConfig{
			Log:     logger,
			Enabled: true,
			Sinks: []event.AuditSink{
				{
					Name:              "test",
					Type:              event.FileSink,
					Format:            event.JSONSinkFormat,
					Path:              auditFile,
					DeliveryGuarantee: event.BestEffortDeliveryGuarantee,
				},
			},
		},
	}

	eventer, err := event.NewEventer(eveCfg)
	require.NoError(t, err)

	m := &delegateMock{}
	m.On("ResolveTokenAndDefaultMeta", "", (*acl.EnterpriseMeta)(nil), (*acl.AuthorizerContext)(nil)).
		Once().
		Return(resolver.Result{
			ACLIdentity: structs.ACLIdentity(&structs.ACLToken{
				AccessorID: "bbf15964-b7ad-4f81-bdfe-9765c0cf8d06",
				SecretID:   "20a5cf51-f36e-42bf-8ff6-6157cbfd5bd1",
			}),
		}, nil)

	// this should be enough for this tests purposes. We dont actually need
	// a fully functioning agent.
	handlers := HTTPHandlers{
		agent: &Agent{
			logger:   logger,
			delegate: m,
			enterpriseAgent: enterpriseAgent{
				eventer: eventer,
			},
			config: &config.RuntimeConfig{
				EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
					AuditEnabled: true,
				},
			},
			baseDeps: BaseDeps{
				Deps: consul.Deps{
					EnterpriseDeps: consul.EnterpriseDeps{
						LicenseManager: mockLicenseManager(t),
					},
				},
			},
		},
	}

	w := &mockResponseWriter{}
	r := httptest.NewRequest("GET", "/v1/agent/metrics/stream", nil)
	gw := &gziphandler.GzipResponseWriter{
		ResponseWriter: w,
	}

	var jsonContent string
	handler := func(w http.ResponseWriter, r *http.Request) {
		// set status code to 429 to trigger the audit log
		w.WriteHeader(http.StatusOK)
		// write a big jsonContent response to trigger the gzip handler more than gziphandler.DefaultMinSize. i.e. 1400 bytes
		// 14 bytes json
		jsonElement := `{"foo": "bar"}`
		jsonContent = "["
		listSize := 100
		for i := 0; i < listSize; i++ {
			jsonContent = jsonContent + jsonElement
			if i < (listSize - 1) {
				jsonContent = jsonContent + ","
			}
		}
		jsonContent = jsonContent + "]"
		//writing multiple times but only one entry should be there in the audit log
		w.Write([]byte(jsonContent))
		w.Write([]byte(jsonContent))
		w.Write([]byte(jsonContent))
		w.Write([]byte(jsonContent))
	}

	// calling the handler, which will trigger the audit log
	handlers.enterpriseRequest(gw, r, handler)

	gw.Close()

	// sleep for a second to allow the audit log to be written
	time.Sleep(1 * time.Second)

	isASCII := func(s string) bool {
		for i := 0; i < len(s); i++ {
			if s[i] > unicode.MaxASCII {
				return false
			}
		}
		return true
	}

	// Checking audit log file
	auditFileContent, err := os.ReadFile(auditFile)
	require.NoError(t, err)

	// there should be only one entry for the stream endpoint
	require.Equal(t, 1, strings.Count(string(auditFileContent), "OperationComplete"))

	for _, line := range string(auditFileContent) {
		require.True(t, isASCII(string(line)), "audit log shall only contain the ASCII characters")
	}

	// Checking http response should be gzipped
	result := w.ToBytes()
	var hasOnlyASCII bool
	hasOnlyASCII = true
	for _, line := range string(result) {
		hasOnlyASCII = hasOnlyASCII && isASCII(string(line))
	}

	require.False(t, hasOnlyASCII, "expecting the zip encoded response for body greater than 1044 bytes")
}
