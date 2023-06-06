//go:build consulent
// +build consulent

package event

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"
)

const (
	auditSalt = "d28fe7f7b038549a358232ffb82fe904b378130b931732b32b58bcbb5220f20d"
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
	ac := AuditConfig{AuditSalt: auditSalt}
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
		{
			name:     "with non sensitive data",
			data:     []byte(`{"Name":{"baz": [1,true]}}`),
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"Name": map[string]any{"baz": []any{float64(1), true}},
			},
		},
		{
			name:     "with non sensitive data",
			data:     []byte(`{"UnknownField":{"baz": [1,true]}}`),
			endpoint: "/v1/acl/policy",
			expected: map[string]any{
				"UnknownField": map[string]any{"baz": []any{
					"hmac_sha256:a3dd98def59c0537e8c502a8f2ee17e40b5b2547265a137809fe159047954071",
					"hmac_sha256:d2d59513dae6a129bcb6f0beec0d4d6c8c6009b16ded2065fe3ed3216b36d113",
				}},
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
	ac := AuditConfig{AuditSalt: auditSalt}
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
				"hmac_sha256:7c0a942828a204a8b3e4eb99e57df582304778657d26dc8aef97b04ed7271355",
				"hmac_sha256:c0692346efea6404444bba90c53721d644e5181047a2eaa3a5440237ecaa1932",
				"hmac_sha256:c0692346efea6404444bba90c53721d644e5181047a2eaa3a5440237ecaa1932",
				"hmac_sha256:d2d59513dae6a129bcb6f0beec0d4d6c8c6009b16ded2065fe3ed3216b36d113",
				"hmac_sha256:aa724f303da173d059e4bc9933e2da0118c20d300aefaeba7b1225d846b09207",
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
