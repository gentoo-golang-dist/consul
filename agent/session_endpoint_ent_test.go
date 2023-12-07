//go:build consulent

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func insertTestNamespace(t *testing.T, a *TestAgent, ns string) {
	t.Helper()

	var out pbnamespace.Namespace
	req := &pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name:        ns,
			Description: ns,
		},
	}
	if err := a.RPC(context.Background(), "Namespace.Write", req, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
}

func insertTestPartition(t *testing.T, a *TestAgent, ap string) {
	t.Helper()

	req := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:        ap,
			Description: ap,
		},
	}
	if _, err := a.rpcClientPartitions.Write(context.Background(), &req); err != nil {
		t.Fatalf("err: %v", err)
	}
}

func verifyNamespacedSession(r testutil.TestingTB, a *TestAgent, want structs.Session) {
	args := &structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		SessionID:      want.ID,
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: want.Namespace},
	}
	var out structs.IndexedSessions
	if err := a.RPC(context.Background(), "Session.Get", args, &out); err != nil {
		r.Fatalf("err: %v", err)
	}
	if len(out.Sessions) != 1 {
		r.Fatalf("expected 1 session, got %d", len(out.Sessions))
	}

	// Make a copy so we don't modify the state store copy for an in-mem
	// RPC and zero out the Raft info for the compare.
	got := *(out.Sessions[0])
	got.CreateIndex = 0
	got.ModifyIndex = 0
	assert.Equal(r, want, got)
}

func TestSessionCreate_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	insertTestNamespace(t, a, "foo")
	entMeta := acl.EnterpriseMeta{Partition: pbpartition.DefaultName, Namespace: "foo"}

	node := &structs.RegisterRequest{
		Datacenter: "dc1",
		Node:       a.Config.NodeName,
		Address:    "127.0.0.1",
		Service: &structs.NodeService{
			ID:             "foo-svc",
			Service:        "foo-svc",
			Port:           1234,
			EnterpriseMeta: entMeta,
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    a.config.NodeName,
				CheckID: "foo-node",
				Status:  api.HealthPassing,
			},
			&structs.HealthCheck{
				CheckID:        types.CheckID("foo-svc"),
				ServiceID:      "foo-svc",
				Status:         api.HealthPassing,
				EnterpriseMeta: entMeta,
			},
		},
	}

	var out struct{}
	if err := a.RPC(context.Background(), "Catalog.Register", node, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	svc2 := &structs.RegisterRequest{
		Datacenter:     "dc1",
		Node:           a.Config.NodeName,
		Address:        "127.0.0.1",
		SkipNodeUpdate: true,
		Check: &structs.HealthCheck{
			CheckID:   "consul",
			Node:      a.Config.NodeName,
			Name:      "consul",
			ServiceID: "consul",
			Status:    api.HealthPassing,
		},
	}

	if err := a.RPC(context.Background(), "Catalog.Register", svc2, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create a session in a custom namespace
	retry.Run(t, func(r *retry.R) {
		body := bytes.NewBuffer(nil)
		enc := json.NewEncoder(body)
		raw := map[string]interface{}{
			"Name":          "my-cool-session",
			"Node":          a.Config.NodeName,
			"ServiceChecks": []structs.ServiceCheck{{ID: "foo-svc", Namespace: entMeta.Namespace}},
			"NodeChecks":    []string{"foo-node"},
			"LockDelay":     "20s",
		}
		enc.Encode(raw)

		req, _ := http.NewRequest("PUT", "/v1/session/create?ns=foo", body)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionCreate(resp, req)
		if err != nil {
			r.Fatalf("err: %v", err)
		}

		want := structs.Session{
			ID:             obj.(sessionCreateResponse).ID,
			Name:           "my-cool-session",
			Node:           a.Config.NodeName,
			ServiceChecks:  []structs.ServiceCheck{{ID: "foo-svc", Namespace: entMeta.Namespace}},
			NodeChecks:     []string{"foo-node"},
			LockDelay:      20 * time.Second,
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: entMeta,
		}
		verifyNamespacedSession(r, a, want)
	})

	// Creating a session without passing a namespace places it in the default namespace
	retry.Run(t, func(r *retry.R) {
		body := bytes.NewBuffer(nil)
		enc := json.NewEncoder(body)
		raw := map[string]interface{}{
			"Name":       "my-default-ns-session",
			"Node":       a.Config.NodeName,
			"Checks":     []types.CheckID{"consul"},
			"NodeChecks": []string{string(structs.SerfCheckID)},
			"LockDelay":  "20s",
		}
		enc.Encode(raw)

		req, _ := http.NewRequest("PUT", "/v1/session/create", body)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionCreate(resp, req)
		if err != nil {
			r.Fatalf("err: %v", err)
		}

		want := structs.Session{
			ID:             obj.(sessionCreateResponse).ID,
			Name:           "my-default-ns-session",
			Node:           a.Config.NodeName,
			Checks:         []types.CheckID{"consul"},
			NodeChecks:     []string{string(structs.SerfCheckID)}, // Serf check is attached if none was provided
			LockDelay:      20 * time.Second,
			Behavior:       structs.SessionKeysRelease,
			EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
		}
		verifyNamespacedSession(r, a, want)
	})
}

func TestSessionDestroy_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")
	id := makeTestNamespacedSession(t, a.srv, "foo")

	req, _ := http.NewRequest("PUT", "/v1/session/destroy/"+id+"?ns=foo", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.SessionDestroy(resp, req)
	require.NoError(t, err)
	if resp := obj.(bool); !resp {
		t.Fatalf("should succeed")
	}
}

func TestSessionTTLRenew_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// t.Parallel() // timing test. no parallel
	ttl := 250 * time.Millisecond
	a := NewTestAgent(t, `
		session_ttl_min = "250ms"
	`)
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	id := makeTestNamespacedSessionTTL(t, a.srv, ttl.String(), "foo")

	req, _ := http.NewRequest("GET", "/v1/session/list?ns=foo", nil)
	resp := httptest.NewRecorder()
	obj, err := a.srv.SessionList(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	respObj, ok := obj.(structs.Sessions)
	if !ok {
		t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
	}
	if len(respObj) != 1 {
		t.Fatalf("expected 1 session, got %d", len(respObj))
	}
	for _, s := range respObj {
		if s.TTL != ttl.String() {
			t.Fatalf("bad ttl: expected %s, got %s", ttl.String(), s.TTL)
		}
	}

	// Sleep to consume some time before renew
	sleepFor := ttl * structs.SessionTTLMultiplier / 3
	if sleepFor <= 0 {
		t.Fatalf("timing tests need to sleep")
	}
	time.Sleep(sleepFor)

	req, _ = http.NewRequest("PUT", "/v1/session/renew/"+id+"?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.SessionRenew(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if obj == nil {
		t.Fatalf("session '%s' expired before renewal", id)
	}
	respObj, ok = obj.(structs.Sessions)
	if !ok {
		t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
	}
	if len(respObj) != 1 {
		t.Fatalf("expected 1 session, got %d", len(respObj))
	}
	if respObj[0].TTL != ttl.String() {
		t.Fatalf("bad ttl: expected %s, got %s", ttl.String(), respObj[0].TTL)
	}

	// now wait for timeout and expect session to get destroyed
	time.Sleep(ttl * structs.SessionTTLMultiplier)

	retry.Run(t, func(r *retry.R) {
		req, _ = http.NewRequest("GET", "/v1/session/info/"+id+"?ns=foo", nil)
		resp = httptest.NewRecorder()
		obj, err = a.srv.SessionGet(resp, req)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		respObj, ok = obj.(structs.Sessions)
		if !ok {
			r.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 0 {
			r.Fatalf("session '%s' should have been destroyed", id)
		}
	})
}

func TestSessionGet_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	t.Run("get namespaced session", func(t *testing.T) {
		insertTestNamespace(t, a, "foo")
		id := makeTestNamespacedSession(t, a.srv, "foo")

		req, _ := http.NewRequest("GET", "/v1/session/info/"+id+"?ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionGet(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 1 {
			t.Fatalf("expected 1 session, got %d", len(respObj))
		}
	})
}

func TestSessionList_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	t.Run("list sessions when no sessions exist", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/session/list?ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if respObj == nil || len(respObj) != 0 {
			t.Fatalf("expected empty response, got %+v", respObj)
		}
	})

	t.Run("sessions in one namespace should not be visible from another", func(t *testing.T) {
		makeTestNamespacedSession(t, a.srv, "foo")
		makeTestNamespacedSession(t, a.srv, "foo")

		insertTestNamespace(t, a, "bar")
		makeTestNamespacedSession(t, a.srv, "bar")

		// List all sessions in the 'bar' namespace, there should only be one
		req, _ := http.NewRequest("GET", "/v1/session/list?ns=bar", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 1 {
			t.Fatalf("expected 1 session, got %d", len(respObj))
		}
		if respObj[0].Namespace != "bar" {
			t.Fatalf("found session from unexpected namesapce")
		}
	})

	t.Run("list sessions in one namespace", func(t *testing.T) {
		// List all sessions in the 'bar' namespace
		req, _ := http.NewRequest("GET", "/v1/session/list?ns=bar", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 1 {
			t.Fatalf("expected 1 session, got %d", len(respObj))
		}
		if respObj[0].Namespace != "bar" {
			t.Fatalf("got session from namespace %s when querying bar", respObj[0].Namespace)
		}
	})

	t.Run("list sessions in all namespaces", func(t *testing.T) {
		// Add more sessions in a new namespace
		for i := 0; i < 5; i++ {
			makeTestNamespacedSession(t, a.srv, pbnamespace.DefaultName)
		}

		// List all sessions across all namespaces ("*")
		req, _ := http.NewRequest("GET", "/v1/session/list?ns=*", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionList(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}

		// Expect 5 in default ns, 1 in bar, 2 in foo
		if len(respObj) != 8 {
			t.Fatalf("expected 8 sessions, got %d", len(respObj))
		}
	})
}

func TestSessionsForNode_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	t.Run("list node-sessions when none exist", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/v1/session/node/"+a.Config.NodeName+"?ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionsForNode(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if respObj == nil || len(respObj) != 0 {
			t.Fatalf("expected empty response, got %+v", respObj)
		}
	})

	t.Run("list node-sessions in one ns", func(t *testing.T) {
		for i := 0; i < 5; i++ {
			makeTestNamespacedSession(t, a.srv, "foo")
		}

		req, _ := http.NewRequest("GET", "/v1/session/node/"+a.Config.NodeName+"?ns=foo", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionsForNode(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 5 {
			t.Fatalf("expected 5 sessions, got %d", len(respObj))
		}
	})

	t.Run("list node-sessions in all ns", func(t *testing.T) {
		for i := 0; i < 5; i++ {
			makeTestNamespacedSession(t, a.srv, pbnamespace.DefaultName)
		}

		req, _ := http.NewRequest("GET", "/v1/session/node/"+a.Config.NodeName+"?ns=*", nil)
		resp := httptest.NewRecorder()
		obj, err := a.srv.SessionsForNode(resp, req)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		respObj, ok := obj.(structs.Sessions)
		if !ok {
			t.Fatalf("wrong return type, expected structs.Sessions, got %T", obj)
		}
		if len(respObj) != 10 {
			t.Fatalf("expected 10 sessions, got %d", len(respObj))
		}
	})
}

func TestSessionDeleteDestroy_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")
	insertTestNamespace(t, a, "foo")

	id := makeTestNamespacedSessionDelete(t, a.srv, "foo")

	// Try to acquire the session from a key in a different namespace (default)
	buf := bytes.NewBuffer([]byte("test"))
	req, _ := http.NewRequest("PUT", "/v1/kv/ephemeral?acquire="+id, buf)
	resp := httptest.NewRecorder()
	_, err := a.srv.KVSEndpoint(resp, req)
	if err == nil {
		t.Fatalf("should not be able to acquire session in different namespace from key")
	}

	// Try to acquire the session from a key in the correct namespace (foo)
	buf = bytes.NewBuffer([]byte("test"))
	req, _ = http.NewRequest("PUT", "/v1/kv/ephemeral?acquire="+id+"&ns=foo", buf)
	resp = httptest.NewRecorder()
	obj, err := a.srv.KVSEndpoint(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if res := obj.(bool); !res {
		t.Fatalf("should work")
	}

	// now destroy the session, this should delete the key created above
	req, _ = http.NewRequest("PUT", "/v1/session/destroy/"+id+"?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, err = a.srv.SessionDestroy(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if resp := obj.(bool); !resp {
		t.Fatalf("should succeed")
	}

	// Verify that the key is gone
	req, _ = http.NewRequest("GET", "/v1/kv/ephemeral?ns=foo", nil)
	resp = httptest.NewRecorder()
	obj, _ = a.srv.KVSEndpoint(resp, req)
	res, found := obj.(structs.DirEntries)
	if found || len(res) != 0 {
		t.Fatalf("expected empty response, got %+v", res)
	}
}

func makeTestNamespacedSession(t *testing.T, srv *HTTPHandlers, ns string) string {
	t.Helper()

	url := "/v1/session/create"
	if ns != "" && ns != pbnamespace.DefaultName {
		url += fmt.Sprintf("?ns=%s", ns)
	}
	req, _ := http.NewRequest("PUT", url, nil)
	resp := httptest.NewRecorder()
	obj, err := srv.SessionCreate(resp, req)
	require.NoError(t, err)

	sessResp := obj.(sessionCreateResponse)
	return sessResp.ID
}

func makeTestNamespacedSessionDelete(t *testing.T, srv *HTTPHandlers, ns string) string {
	// Create Session with delete behavior
	body := bytes.NewBuffer(nil)
	enc := json.NewEncoder(body)
	raw := map[string]interface{}{
		"Behavior": "delete",
	}
	enc.Encode(raw)

	url := "/v1/session/create"
	if ns != "" && ns != pbnamespace.DefaultName {
		url += fmt.Sprintf("?ns=%s", ns)
	}
	req, _ := http.NewRequest("PUT", url, body)
	resp := httptest.NewRecorder()
	obj, err := srv.SessionCreate(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	sessResp := obj.(sessionCreateResponse)
	return sessResp.ID
}

func makeTestNamespacedSessionTTL(t *testing.T, srv *HTTPHandlers, ttl string, ns string) string {
	// Create Session with TTL
	body := bytes.NewBuffer(nil)
	enc := json.NewEncoder(body)
	raw := map[string]interface{}{
		"TTL": ttl,
	}
	enc.Encode(raw)

	url := "/v1/session/create"
	if ns != "" && ns != pbnamespace.DefaultName {
		url += fmt.Sprintf("?ns=%s", ns)
	}
	req, _ := http.NewRequest("PUT", url, body)
	resp := httptest.NewRecorder()
	obj, err := srv.SessionCreate(resp, req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	sessResp := obj.(sessionCreateResponse)
	return sessResp.ID
}
