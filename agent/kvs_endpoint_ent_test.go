//go:build consulent
// +build consulent

package agent

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/testrpc"

	"github.com/hashicorp/consul/agent/structs"
)

func TestKVSEndpoint_PUT_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Should not be able to put to namespace that doesn't exist
	buf := bytes.NewBuffer([]byte("test"))
	req, _ := http.NewRequest("PUT", "/v1/kv/zip?ns=dne", buf)
	resp := httptest.NewRecorder()
	_, err := a.srv.KVSEndpoint(resp, req)
	if err == nil || !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}
}

func TestKVSEndpoint_Wildcard_PUT_GET_DELETE(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	entries := map[string][]string{
		"default": {"baz", "foo/sub2"},
		"foo":     {"bar", "foo/sub1", "baz"},
	}

	// Should not be able to put to wildcard namespace
	buf := bytes.NewBuffer([]byte("test"))
	req, _ := http.NewRequest("PUT", "/v1/kv/zip?ns=*", buf)
	resp := httptest.NewRecorder()
	_, err := a.srv.KVSEndpoint(resp, req)
	if err == nil && !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}

	for ns, keys := range entries {
		for _, key := range keys {
			buf := bytes.NewBuffer([]byte("test"))
			req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?ns="+ns, buf)
			resp := httptest.NewRecorder()
			obj, err := a.srv.KVSEndpoint(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			if res := obj.(bool); !res {
				t.Fatalf("should work")
			}
		}
	}

	// Should not be able to delete entries with wildcard ns, so key should be present later
	req, _ = http.NewRequest("DELETE", "/v1/kv/bar?ns=*", nil)
	resp = httptest.NewRecorder()
	_, err = a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should have failed")
	}

	// All keys should be present
	for ns, keys := range entries {
		for _, key := range keys {
			req, _ := http.NewRequest("GET", "/v1/kv/"+key+"?ns="+ns, nil)
			resp := httptest.NewRecorder()
			obj, err := a.srv.KVSEndpoint(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}
			assertIndex(t, resp)

			res, ok := obj.(structs.DirEntries)
			if !ok {
				t.Fatalf("should work")
			}
			if len(res) != 1 {
				t.Fatalf("bad length: %d", len(res))
			}
			if res[0].Key != key {
				t.Fatalf("bad key: %s", res[0].Key)
			}
		}
	}

	// Should not be able to get single key with wildcard ns
	req, _ = http.NewRequest("GET", "/v1/kv/bar?ns=*", nil)
	resp = httptest.NewRecorder()
	_, err = a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should not work")
	}

	// Should be able to delete all keys across namespaces
	for ns, keys := range entries {
		for _, key := range keys {
			req, _ := http.NewRequest("DELETE", "/v1/kv/"+key+"?ns="+ns, nil)
			resp := httptest.NewRecorder()
			if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
				t.Fatalf("err: %v", err)
			}
		}
	}
}

func TestKVSEndpoint_PUT_GET_DELETE_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	keys := map[string]string{
		"baz":      "default",
		"bar":      "foo",
		"foo/sub1": "foo",
		"foo/sub2": "",
	}

	for key, ns := range keys {
		buf := bytes.NewBuffer([]byte("test"))
		req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?ns="+ns, buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	for key, ns := range keys {
		if ns == "" {
			ns = "default"
		}
		req, _ := http.NewRequest("GET", "/v1/kv/"+key+"?ns="+ns, nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		assertIndex(t, resp)

		res, ok := obj.(structs.DirEntries)
		if !ok {
			t.Fatalf("should work")
		}
		if len(res) != 1 {
			t.Fatalf("bad length: %d", len(res))
		}
		if res[0].Key != key {
			t.Fatalf("bad key: %s", res[0].Key)
		}
	}

	for key, ns := range keys {
		req, _ := http.NewRequest("DELETE", "/v1/kv/"+key+"?ns="+ns, nil)
		resp := httptest.NewRecorder()
		if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
			t.Fatalf("err: %v", err)
		}
	}
}

func TestKVSEndpoint_Recurse_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	keys := map[string]string{
		"baz":      "default",
		"bar":      "foo",
		"foo":      "foo",
		"foo/sub1": "foo",
		"foo/sub2": "",
	}

	for key, ns := range keys {
		buf := bytes.NewBuffer([]byte("test"))
		req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?ns="+ns, buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		// Get all the keys in all namespaces
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse&ns=*", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		assertIndex(t, resp)

		res, ok := obj.(structs.DirEntries)
		if !ok {
			t.Fatalf("should work")
		}
		if len(res) != len(keys) {
			t.Fatalf("bad length: %d", len(res))
		}
		want := []string{"baz", "foo/sub2", "bar", "foo", "foo/sub1"}
		for idx, entry := range res {
			if entry.Key != want[idx] {
				t.Fatalf("expected key %s, got %s", want[idx], entry.Key)
			}
		}
	}

	{
		// Delete all keys in foo
		req, _ := http.NewRequest("DELETE", "/v1/kv/?recurse&ns=foo", nil)
		resp := httptest.NewRecorder()
		if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	{
		// No keys should remain in foo
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse&ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if obj != nil {
			t.Fatalf("expected nil, got: %+v", obj)
		}
	}

	{
		// All keys in default ns should still be present
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		res, ok := obj.(structs.DirEntries)
		if !ok {
			t.Fatalf("should work")
		}
		if len(res) != 2 {
			t.Fatalf("expected 2 entries in default ns, got %d", len(res))
		}
		want := []string{"baz", "foo/sub2"}
		for idx, entry := range res {
			if entry.Key != want[idx] {
				t.Fatalf("expected key %s, got %s", want[idx], entry.Key)
			}
		}
	}
}

func TestKVSEndpoint_DELETE_CAS_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	{
		buf := bytes.NewBuffer([]byte("foo val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test&ns=foo", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		buf := bytes.NewBuffer([]byte("def val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Get the entry in the default ns
	req, _ := http.NewRequest("GET", "/v1/kv/test", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok := obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in default ns")
	}
	defaultEntry := res[0]

	// Get the entry in the foo ns
	req, _ = http.NewRequest("GET", "/v1/kv/test&ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok = obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in foo ns")
	}
	fooEntry := res[0]

	// Create a CAS request, with index from key in different ns
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("DELETE", fmt.Sprintf("/v1/kv/test?cas=%d", fooEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if ok := obj.(bool); ok {
			t.Fatalf("should have failed")
		}
	}

	// Create a CAS request, good index
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("DELETE", fmt.Sprintf("/v1/kv/test?cas=%d", defaultEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Verify the delete
	req, _ = http.NewRequest("GET", "/v1/kv/test", nil)
	resp = httptest.NewRecorder()
	obj, _ = a.srv.KVSEndpoint(resp, req)
	if obj != nil {
		t.Fatalf("should be destroyed")
	}
}

func TestKVSEndpoint_CAS_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	{
		buf := bytes.NewBuffer([]byte("foo val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test?flags=50&ns=foo", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		buf := bytes.NewBuffer([]byte("def val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test?flags=51", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Get the entry in the default ns
	req, _ := http.NewRequest("GET", "/v1/kv/test", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok := obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in default ns")
	}
	defaultEntry := res[0]

	// Get the entry in the foo ns
	req, _ = http.NewRequest("GET", "/v1/kv/test?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok = obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in foo ns")
	}
	fooEntry := res[0]

	// Create a CAS request, with bad index from key in different ns
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("PUT", fmt.Sprintf("/v1/kv/test?flags=42&ns=foo&cas=%d", defaultEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if ok := obj.(bool); ok {
			t.Fatalf("should have failed")
		}
	}

	// Create a CAS request, good index
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("PUT", fmt.Sprintf("/v1/kv/test?flags=42&cas=%d&ns=foo", fooEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Verify the update
	req, _ = http.NewRequest("GET", "/v1/kv/test?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, _ = a.srv.KVSEndpoint(resp, req)
	d := obj.(structs.DirEntries)[0]
	if d.Flags != 42 {
		t.Fatalf("bad flag: %d", d.Flags)
	}
	if string(d.Value) != "zip" {
		t.Fatalf("bad value: %s", d.Value)
	}
}

func TestKVSEndpoint_ListKeys_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	keys := map[string]string{
		"baz":      "default",
		"bar":      "foo",
		"foo":      "foo",
		"foo/sub1": "foo",
		"foo/sub2": "",
	}

	for key, ns := range keys {
		buf := bytes.NewBuffer([]byte("test"))
		req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?ns="+ns, buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		// Get all the keys
		req, _ := http.NewRequest("GET", "/v1/kv/?keys&seperator=/&ns=*", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		assertIndex(t, resp)

		got, ok := obj.([]string)
		if !ok {
			t.Fatalf("should work")
		}

		want := []string{"baz", "foo/", "bar", "foo"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("bad: %v", got)
		}
	}

	{
		// Get all the keys in foo ns
		req, _ := http.NewRequest("GET", "/v1/kv/?keys&seperator=/&ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		assertIndex(t, resp)

		got, ok := obj.([]string)
		if !ok {
			t.Fatalf("should work")
		}

		want := []string{"bar", "foo", "foo/"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("bad: %v", got)
		}
	}
}

func TestKVSEndpoint_AcquireRelease_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	// Create a key in default ns
	buf := bytes.NewBuffer([]byte("foo val"))
	req, _ := http.NewRequest("PUT", "/v1/kv/test", buf)
	resp := httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if res := obj.(bool); !res {
		t.Fatalf("should work")
	}

	// Should not be able to acquire lock if PUT is in default ns and session in foo ns
	id := makeTestEntSession(t, a.srv, "foo", "default")
	req, _ = http.NewRequest("PUT", "/v1/kv/test?acquire="+id, bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	_, err = a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should not work")
	}

	// Should acquire lock if session and key are in same ns
	req, _ = http.NewRequest("PUT", "/v1/kv/test?acquire="+id+"&ns=foo", bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ok := obj.(bool); !ok {
		t.Fatalf("should work")
	}

	// Verify key in foo ns has the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d := obj.(structs.DirEntries)[0]

	// Check the flags
	if d.Session != id {
		t.Fatalf("bad session: %v", d.Session)
	}

	// Verify key in default ns does not have the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d = obj.(structs.DirEntries)[0]
	if d.Session != "" {
		t.Fatalf("bad session: %v", d.Session)
	}

	// Release the lock
	req, _ = http.NewRequest("PUT", "/v1/kv/test?ns=foo&release="+id, bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if res := obj.(bool); !res {
		t.Fatalf("should work")
	}

	// Verify we do not have the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d = obj.(structs.DirEntries)[0]

	// Check the flags
	if d.Session != "" {
		t.Fatalf("bad session: %v", d.Session)
	}
}

func TestKVSEndpoint_DELETE_ConflictingFlags_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	req, _ := http.NewRequest("DELETE", "/v1/kv/test?recurse&cas=0", nil)
	resp := httptest.NewRecorder()
	if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
		t.Fatalf("err: %v", err)
	}

	if resp.Code != 400 {
		t.Fatalf("expected 400, got %d", resp.Code)
	}
	if !bytes.Contains(resp.Body.Bytes(), []byte("Conflicting")) {
		t.Fatalf("expected conflicting args error")
	}
}

func makeTestEntSession(t *testing.T, srv *HTTPHandlers, ns string, ap string) string {
	url := fmt.Sprintf("/v1/session/create?ns=%s&partition=%s", ns, ap)
	req, _ := http.NewRequest("PUT", url, nil)
	resp := httptest.NewRecorder()
	obj, err := srv.SessionCreate(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	sessResp := obj.(sessionCreateResponse)
	return sessResp.ID
}

func TestKVSEndpoint_PUT_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	// Should not be able to put to namespace that doesn't exist
	buf := bytes.NewBuffer([]byte("test"))
	req, _ := http.NewRequest("PUT", "/v1/kv/zip?partition=dne-team", buf)
	resp := httptest.NewRecorder()
	_, err := a.srv.KVSEndpoint(resp, req)
	if err == nil || !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}
}

func TestKVSEndpoint_PUT_GET_DELETE_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestPartition(t, a, "foo-team")

	entries := map[string][]string{
		"default":  {"baz", "foo/sub2"},
		"foo-team": {"bar", "foo/sub1", "baz"},
	}

	// Should not be able to put to wildcard namespace
	buf := bytes.NewBuffer([]byte("test"))
	req, _ := http.NewRequest("PUT", "/v1/kv/zip?partition=*", buf)
	resp := httptest.NewRecorder()
	_, err := a.srv.KVSEndpoint(resp, req)
	if err == nil && !strings.Contains(err.Error(), "invalid namespace") {
		t.Fatalf("err: %v", err)
	}

	for ap, keys := range entries {
		for _, key := range keys {
			buf := bytes.NewBuffer([]byte("test"))
			req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?partition="+ap, buf)
			resp := httptest.NewRecorder()
			obj, err := a.srv.KVSEndpoint(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}

			if res := obj.(bool); !res {
				t.Fatalf("should work")
			}
		}
	}

	// Should not be able to delete entries with wildcard ap, so key should be present later
	req, _ = http.NewRequest("DELETE", "/v1/kv/bar?partition=*", nil)
	resp = httptest.NewRecorder()
	_, err = a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should have failed")
	}

	// All keys should be present
	for ap, keys := range entries {
		for _, key := range keys {
			req, _ := http.NewRequest("GET", "/v1/kv/"+key+"?partition="+ap, nil)
			resp := httptest.NewRecorder()
			obj, err := a.srv.KVSEndpoint(resp, req)
			if err != nil {
				t.Fatalf("err: %v", err)
			}
			assertIndex(t, resp)

			res, ok := obj.(structs.DirEntries)
			if !ok {
				t.Fatalf("should work")
			}
			if len(res) != 1 {
				t.Fatalf("bad length: %d", len(res))
			}
			if res[0].Key != key {
				t.Fatalf("bad key: %s", res[0].Key)
			}
		}
	}

	// Should not be able to get single key with wildcard ap
	req, _ = http.NewRequest("GET", "/v1/kv/bar?partition=*", nil)
	resp = httptest.NewRecorder()
	_, err = a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should not work")
	}

	// Should be able to delete all keys across namespaces
	for ap, keys := range entries {
		for _, key := range keys {
			req, _ := http.NewRequest("DELETE", "/v1/kv/"+key+"?partition="+ap, nil)
			resp := httptest.NewRecorder()
			if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
				t.Fatalf("err: %v", err)
			}
		}
	}
}

func TestKVSEndpoint_Recurse_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestPartition(t, a, "foo-team")

	keys := map[string]string{
		"baz":      "default",
		"bar":      "foo-team",
		"foo":      "foo-team",
		"foo/sub1": "foo-team",
		"foo/sub2": "",
	}

	for key, ap := range keys {
		buf := bytes.NewBuffer([]byte("test"))
		req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?partition="+ap, buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		// Get all the keys in all namespaces
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse&partition=*", nil)
		resp := httptest.NewRecorder()
		_, err := a.srv.KVSEndpoint(resp, req)
		if err == nil {
			t.Fatalf("should return an error, * partition is not permitted")
		}
	}

	{
		// Delete all keys in foo
		req, _ := http.NewRequest("DELETE", "/v1/kv/?recurse&partition=foo-team", nil)
		resp := httptest.NewRecorder()
		if _, err := a.srv.KVSEndpoint(resp, req); err != nil {
			t.Fatalf("err: %v", err)
		}
	}

	{
		// No keys should remain in foo
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse&partition=foo-team", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if obj != nil {
			t.Fatalf("expected nil, got: %+v", obj)
		}
	}

	{
		// All keys in default ns should still be present
		req, _ := http.NewRequest("GET", "/v1/kv/?recurse", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		res, ok := obj.(structs.DirEntries)
		if !ok {
			t.Fatalf("should work")
		}
		if len(res) != 2 {
			t.Fatalf("expected 2 entries in default partition, got %d", len(res))
		}
		want := []string{"baz", "foo/sub2"}
		for idx, entry := range res {
			if entry.Key != want[idx] {
				t.Fatalf("expected key %s, got %s", want[idx], entry.Key)
			}
		}
	}
}

func TestKVSEndpoint_DELETE_CAS_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestPartition(t, a, "foo-team")

	{
		buf := bytes.NewBuffer([]byte("foo val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test&partition=foo-team", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		buf := bytes.NewBuffer([]byte("def val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Get the entry in the default ns
	req, _ := http.NewRequest("GET", "/v1/kv/test", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok := obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in default ns")
	}
	defaultEntry := res[0]

	// Get the entry in the foo ns
	req, _ = http.NewRequest("GET", "/v1/kv/test&partition=foo-team", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok = obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in foo ns")
	}
	fooEntry := res[0]

	// Create a CAS request, with index from key in different ns
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("DELETE", fmt.Sprintf("/v1/kv/test?cas=%d", fooEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if ok := obj.(bool); ok {
			t.Fatalf("should have failed")
		}
	}

	// Create a CAS request, good index
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("DELETE", fmt.Sprintf("/v1/kv/test?cas=%d", defaultEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Verify the delete
	req, _ = http.NewRequest("GET", "/v1/kv/test", nil)
	resp = httptest.NewRecorder()
	obj, _ = a.srv.KVSEndpoint(resp, req)
	if obj != nil {
		t.Fatalf("should be destroyed")
	}
}

func TestKVSEndpoint_CAS_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestPartition(t, a, "foo-team")

	{
		buf := bytes.NewBuffer([]byte("foo val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test?flags=50&partition=foo-team", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		buf := bytes.NewBuffer([]byte("def val"))
		req, _ := http.NewRequest("PUT", "/v1/kv/test?flags=51", buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Get the entry in the default ns
	req, _ := http.NewRequest("GET", "/v1/kv/test", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok := obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in default ns")
	}
	defaultEntry := res[0]

	// Get the entry in the foo ns
	req, _ = http.NewRequest("GET", "/v1/kv/test?partition=foo-team", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	res, ok = obj.(structs.DirEntries)
	if !ok {
		t.Fatalf("got result of unexpected type %T", obj)
	}
	if len(res) != 1 {
		t.Fatalf("only expected one item in foo ns")
	}
	fooEntry := res[0]

	// Create a CAS request, with bad index from key in different ns
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("PUT", fmt.Sprintf("/v1/kv/test?flags=42&partition=foo-team&cas=%d", defaultEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if ok := obj.(bool); ok {
			t.Fatalf("should have failed")
		}
	}

	// Create a CAS request, good index
	{
		buf := bytes.NewBuffer([]byte("zip"))
		req, _ := http.NewRequest("PUT", fmt.Sprintf("/v1/kv/test?flags=42&cas=%d&partition=foo-team", fooEntry.ModifyIndex), buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	// Verify the update
	req, _ = http.NewRequest("GET", "/v1/kv/test?partition=foo-team", nil)
	resp = httptest.NewRecorder()
	obj, _ = a.srv.KVSEndpoint(resp, req)
	d := obj.(structs.DirEntries)[0]
	if d.Flags != 42 {
		t.Fatalf("bad flag: %d", d.Flags)
	}
	if string(d.Value) != "zip" {
		t.Fatalf("bad value: %s", d.Value)
	}
}

func TestKVSEndpoint_ListKeys_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestPartition(t, a, "foo-team")

	keys := map[string]string{
		"baz":      "default",
		"bar":      "foo-team",
		"foo":      "foo-team",
		"foo/sub1": "foo-team",
		"foo/sub2": "",
	}

	for key, ap := range keys {
		buf := bytes.NewBuffer([]byte("test"))
		req, _ := http.NewRequest("PUT", "/v1/kv/"+key+"?partition="+ap, buf)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}

		if res := obj.(bool); !res {
			t.Fatalf("should work")
		}
	}

	{
		// Get all the keys in foo ns
		req, _ := http.NewRequest("GET", "/v1/kv/?keys&seperator=/&partition=foo-team", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.KVSEndpoint(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		assertIndex(t, resp)

		got, ok := obj.([]string)
		if !ok {
			t.Fatalf("should work")
		}

		want := []string{"bar", "foo", "foo/"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("bad: %v", got)
		}
	}
}

func TestKVSEndpoint_AcquireRelease_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	srv := NewTestAgent(t, "")
	defer srv.Shutdown()

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1")

	insertTestPartition(t, srv, "foo-part")

	// Create srv key in default ns
	buf := bytes.NewBuffer([]byte("foo val"))
	req, _ := http.NewRequest("PUT", "/v1/kv/test", buf)
	resp := httptest.NewRecorder()
	obj, err := srv.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if res := obj.(bool); !res {
		t.Fatalf("should work")
	}

	clientAgent, err := makeClient(t, srv, "foo-part")
	require.NoError(t, err)

	// Should not be able to acquire lock if PUT is to default partition and the session in foo-part partition
	id := makeTestEntSession(t, clientAgent.srv, "default", "foo-part")
	req, _ = http.NewRequest("PUT", "/v1/kv/test?acquire="+id, bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	_, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should not work")
	}

	// Should acquire lock if session and key are in same partition
	req, _ = http.NewRequest("PUT", "/v1/kv/test?acquire="+id+"&partition=foo-part", bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	obj, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if ok := obj.(bool); !ok {
		t.Fatalf("should work")
	}

	// Verify key in foo partition has the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test?partition=foo-part", nil)
	resp = httptest.NewRecorder()
	obj, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d := obj.(structs.DirEntries)[0]

	// Check the flags
	if d.Session != id {
		t.Fatalf("bad session: %v", d.Session)
	}

	// Verify key in default partition does not have the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test", nil)
	resp = httptest.NewRecorder()
	obj, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d = obj.(structs.DirEntries)[0]
	if d.Session != "" {
		t.Fatalf("bad session: %v", d.Session)
	}

	// Release the lock
	req, _ = http.NewRequest("PUT", "/v1/kv/test?partition=foo-part&release="+id, bytes.NewReader(nil))
	resp = httptest.NewRecorder()
	obj, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if res := obj.(bool); !res {
		t.Fatalf("should work")
	}

	// Verify we do not have the lock
	req, _ = http.NewRequest("GET", "/v1/kv/test?partition=foo-part", nil)
	resp = httptest.NewRecorder()
	obj, err = clientAgent.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	d = obj.(structs.DirEntries)[0]

	// Check the flags
	if d.Session != "" {
		t.Fatalf("bad session: %v", d.Session)
	}
}

func makeClient(t *testing.T, srv *TestAgent, partition string) (*TestAgent, error) {
	a := NewTestAgent(t, fmt.Sprintf(`
			server = false
			bootstrap = false
			partition = "%s"`, partition))
	part1AgentLAN := fmt.Sprintf("127.0.0.1:%d", a.Config.SerfPortLAN)
	time.Sleep(1 * time.Second)
	_, err := srv.JoinLAN([]string{part1AgentLAN}, structs.DefaultEnterpriseMetaInPartition(partition))
	if err != nil {
		return nil, err
	}
	testrpc.WaitForLeader(t, a.RPC, "dc1")
	return a, nil
}
