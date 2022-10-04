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
