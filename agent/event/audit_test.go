// +build consulent

package event

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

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
		Version:   VBeta,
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
		fmt.Printf("[TEST] we expect to see a json event shortly, id=%v\n", id)
		err = eventer.Write(AuditEvent, e)
		require.NoError(t, err)
	})

	t.Run("writes audit event to file", func(t *testing.T) {
		id, _ := uuid.GenerateUUID()
		// fixme(kit): which directory _should_ I write to for CI?
		path := fmt.Sprintf("%v.log", id)
		defer deleteFile(t, path)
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

		timeout := 10000 * time.Millisecond

		// fixme(kit): this should slurp the actual event, unmarshal it, and match it to the written event
		logSize, err := futureFileSize(t, path, timeout)
		require.NoError(t, err)
		require.Greater(t, logSize, int64(0), fmt.Sprintf("file was not written , path=%v size=%v", path, logSize))
	})
}

// futureFileSize blocks until the file is available or we hit the timeout
func futureFileSize(t *testing.T, path string, timeout time.Duration) (int64, error) {
	future := make(chan int64)
	go func() {
		future <- fileSize(t, path)
	}()
	select {
	case size := <-future:
		return size, nil
	case <-time.After(timeout):
		return -1, fmt.Errorf("timed out while waiting to stat file, duration=%v", timeout)
	}
}

// retries until we can stat the file at `path` and return its size
func fileSize(t *testing.T, path string) int64 {
	var size int64
	for size == 0 {
		stat, err := os.Stat(path)
		switch {
		// success
		case err == nil:
			size = stat.Size()
			break
		// file doesn't exist yet, keep looping
		case strings.Contains(err.Error(), "no such file or directory"):
			continue
		// something else caused stat to fail, let's abort
		default:
			fmt.Printf("[TEST] sizeFile failed, error=%v\n", err)
			t.Fail()
		}
	}
	return size
}

func deleteFile(t *testing.T, path string) {
	if err := os.Remove(path); err != nil {
		t.Fail()
	}
	fmt.Printf("[TEST] cleaned up file path=%v\n", path)
}
