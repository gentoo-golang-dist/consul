//go:build consulent

package event

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"
)

const (
	testAuditSalt = "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d"
)

func newTestEvent() interface{} {
	id, _ := uuid.GenerateUUID()
	auth := &Auth{
		AccessorID: "",
	}
	req := &Request{
		Operation: "GET",
		Endpoint:  "/v1/kv/test",
	}
	res := &Response{
		Status: "200",
	}
	return AuditPayload{
		ID:        id,
		Version:   V1,
		Timestamp: testTime,
		Type:      HTTPEvent,
		Auth:      auth,
		Request:   req,
		Response:  res,
	}
}

func TestEvent_Audit(t *testing.T) {
	t.Parallel()

	t.Run("writes audit event to stdout", func(t *testing.T) {
		cfg := Config{
			AuditConfig: AuditConfig{
				Enabled: true,
				Sinks: []AuditSink{
					{
						Name:              "test sink",
						Type:              FileSink,
						Format:            JSONSinkFormat,
						Path:              "/dev/stdout",
						DeliveryGuarantee: BestEffortDeliveryGuarantee,
						RotateBytes:       0,
						RotateDuration:    0,
						RotateMaxFiles:    0,
					},
				},
			},
		}
		eventer, err := NewEventer(cfg)
		require.NoError(t, err)

		e := newTestEvent()
		id := e.(AuditPayload).ID
		t.Logf("[TEST] we expect to see a json event shortly, id=%v\n", id)
		err = eventer.Write(AuditEvent, e)
		require.NoError(t, err)
	})

	t.Run("writes audit event to file", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, t.Name())
		defer os.RemoveAll(tmpDir)
		path := filepath.Join(tmpDir, "event.log")

		eventer, err := NewEventer(Config{
			AuditConfig: AuditConfig{
				Enabled: true,
				Sinks: []AuditSink{
					{
						Name:              "test sink",
						Type:              FileSink,
						Format:            JSONSinkFormat,
						Path:              path,
						DeliveryGuarantee: BestEffortDeliveryGuarantee,
					},
				},
			},
		})
		require.NoError(t, err)

		e := newTestEvent()
		err = eventer.Write("audit", e)
		require.NoError(t, err)

		retry.Run(t, func(r *retry.R) {
			fileSizeGreaterThanZero(r, path)
		})
		// TODO: a more complete test would unmarshal the contents of the file
		// and compare it against an expected value.
	})

	t.Run("writes audit event to file with specified file mode", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, t.Name())
		path := filepath.Join(tmpDir, "event.log")

		fileMode := fs.FileMode(0o640)

		eventer, err := NewEventer(Config{
			AuditConfig: AuditConfig{
				Enabled: true,
				Sinks: []AuditSink{
					{
						Name:              "test sink",
						Type:              FileSink,
						Format:            JSONSinkFormat,
						Path:              path,
						Mode:              fileMode,
						DeliveryGuarantee: BestEffortDeliveryGuarantee,
					},
				},
			},
		})
		require.NoError(t, err)

		e := newTestEvent()
		err = eventer.Write("audit", e)
		require.NoError(t, err)

		// Ensure file mode matches requested mode
		retry.Run(t, func(r *retry.R) {
			fileHasCorrectMode(r, path, fileMode)
		})
	})
}

// retries until we can stat the file at `path` and return its size
func fileSizeGreaterThanZero(r *retry.R, path string) {
	stat, err := os.Stat(path)
	switch {
	case err == nil:
		if stat.Size() == 0 {
			r.Errorf("file has 0 bytes")
		}
	case os.IsNotExist(err):
		r.Errorf("file does not exist yet")
	default:
		r.Errorf("failed to stat file: %v", err)
	}
}

// retries until we can stat the file and confirm the desired permission mode
func fileHasCorrectMode(r *retry.R, path string, mode fs.FileMode) {
	stat, err := os.Stat(path)
	switch {
	case err == nil:
		actualMode := stat.Mode()
		if actualMode != mode {
			r.Errorf("File has incorrect mode. Expected: %v, Actual: %v", mode, actualMode)
		}
	case os.IsNotExist(err):
		r.Errorf("file does not exist yet")
	default:
		r.Errorf("failed to stat file: %v", err)
	}
}

func TestBuildRequestBody(t *testing.T) {
	ac := AuditConfig{Enabled: true, AuditSalt: testAuditSalt}
	aclPolicy := structs.ACLPolicy{
		Name:        "test",
		Description: "test token",
	}
	polBytes, _ := json.Marshal(aclPolicy)

	tests := []struct {
		name          string
		data          []byte
		endpoint      string
		expectedError string
		expected      map[string]any
	}{
		{
			name:     "with deny listed endpoint",
			data:     []byte(`{"Name":{"baz": [1,true]}}`),
			expected: nil,
			endpoint: "/v1/snapshot",
		},
		// nested object with allowlisted key: Name on multiple levels
		{
			name:     "with non sensitive data",
			data:     []byte(`{"TopKey":{"Name": [1,true, {"Name":"string"}]}, "AnotherKey": "test"}`),
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"TopKey":     map[string]any{"Name": []any{float64(1), true, map[string]any{"Name": "string"}}},
				"AnotherKey": "hmac_sha256:10f930e1ed9f1d42a080fb5865d1582db1f6f17ac8a80cde712c0948f56093ee",
			},
		},
		{
			name:     "with non sensitive data",
			data:     []byte(`{"UnknownField":{"baz": [1,true]}}`),
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"UnknownField": map[string]any{"baz": []any{
					"hmac_sha256:0d5d7827b5016f37168e5ba7355a7ebcba963079acf261b112a9973d72293404",
					"hmac_sha256:79ff2ddfa5a26607f2fc11a69fd5fe0a143121f09e5a6c9fe0dc6c5a45bc9090",
				}},
			},
		},
		{
			name:     "nil values for unknown fields don't panic",
			data:     []byte(`{"UnknownField":{"baz": [1,true], "test": null}}`),
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"UnknownField": map[string]any{
					"baz": []any{
						"hmac_sha256:0d5d7827b5016f37168e5ba7355a7ebcba963079acf261b112a9973d72293404",
						"hmac_sha256:79ff2ddfa5a26607f2fc11a69fd5fe0a143121f09e5a6c9fe0dc6c5a45bc9090",
					},
					"test": "hmac_sha256:020d4c8b399b8cb639800cf9e78f6ceb2391979b8ccf9fa1816cb7fa5f6da9e8",
				},
			},
		},
		{
			name:     "nil values for known fields don't panic (Hash field)",
			data:     polBytes,
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"CreateIndex": float64(0),
				"ModifyIndex": float64(0),
				"Description": "test token",
				"Hash":        nil,
				"ID":          "",
				"Name":        "test",
				"Rules":       "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := BuildRequestBody(tt.data, tt.endpoint, ac)

			if tt.expectedError == "" {
				require.NoError(t, err)
				require.Equal(t, tt.expected, r)
			}
		})
	}
}

func TestRedactslice(t *testing.T) {
	logger := hclog.NewInterceptLogger(nil)
	ac := AuditConfig{Enabled: true, AuditSalt: testAuditSalt, Log: logger}
	tests := []struct {
		name     string
		endpoint string
		field    string
		value    any
		expected []any
	}{
		{
			name:     "unredacted field with multiple types",
			endpoint: "/v1/acl/policy",
			field:    "Name",
			value: []any{
				"random-value",
				`{"foo":{"baz": [1,2,3]}}`,
			},
			expected: []any{
				"random-value",
				`{"foo":{"baz": [1,2,3]}}`,
			},
		},
		{
			name:     "sensitive field with multiple types",
			endpoint: "/v1/acl/policy",
			field:    "UnknownField",
			value:    []any{"random-value", 2, 459, true, `{"foo":{"baz": [1,2,3]}}`},
			expected: []any{
				"hmac_sha256:d03d6a7fcccf47c399b25c861d3a1d89a3732e8993bb48a68093945854bdf978",
				"hmac_sha256:b0ae71038d8cf81d7fb2d0b2a945080957b22e159591183332368f244e7b65d8",
				"hmac_sha256:177d159675e54fc9e426468c0c96937735a5ba31847e1c026293582dced260b5",
				"hmac_sha256:79ff2ddfa5a26607f2fc11a69fd5fe0a143121f09e5a6c9fe0dc6c5a45bc9090",
				"hmac_sha256:cb8ca3f5a01b1c21bb2b1951a6a64b0754dccb39be5ec9270cd0e496660a5e67",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := redactSlice(tt.field, tt.value, tt.endpoint, ac)

			require.Equal(t, tt.expected, r)
			require.NoError(t, err)
		})
	}
}
