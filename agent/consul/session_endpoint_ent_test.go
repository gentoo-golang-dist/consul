// +build consulent

// TODO (namespaces) (acls) ACL related tests
package consul

import (
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/testrpc"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
)

func TestSession_ApplyGet_Namespaced(t *testing.T) {
	t.Parallel()
	dir1, s1 := testServer(t)

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Just add a node
	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"})

	entMeta := structs.EnterpriseMeta{Namespace: "foo"}
	arg := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node:           "foo",
			Name:           "my-session",
			EnterpriseMeta: entMeta,
		},
	}
	var out string
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify session is visible
	state := s1.fsm.State()
	_, s, err := state.SessionGet(nil, out, &arg.Session.EnterpriseMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s == nil {
		t.Fatalf("session should exist after being created")
	}
	if s.Node != "foo" {
		t.Fatalf("expected node foo, got %s", s.Node)
	}
	if s.Name != "my-session" {
		t.Fatalf("expected session my-session, got %s", s.Name)
	}
	if s.Namespace != entMeta.Namespace {
		t.Fatalf("expected namespace %s, got %s", entMeta.Namespace, s.Namespace)
	}

	// Verify session in namespace foo is not visible to requests for namespace bar
	_, s, err = state.SessionGet(nil, out, &structs.EnterpriseMeta{Namespace: "bar"})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s != nil {
		t.Fatalf("there should not be any sessions in this namespace")
	}
}

func TestSession_DeleteApply_Namespaced(t *testing.T) {
	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	// Just add a node
	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"})

	entMeta := structs.EnterpriseMeta{Namespace: "foo"}
	arg := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node:           "foo",
			Name:           "my-session",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: entMeta,
		},
	}
	var out string
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	id := out

	// Verify
	state := s1.fsm.State()
	_, s, err := state.SessionGet(nil, out, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s == nil {
		t.Fatalf("should not be nil")
	}
	if s.Node != "foo" {
		t.Fatalf("expected node foo, got %s", s.Node)
	}
	if s.Name != "my-session" {
		t.Fatalf("expected session my-session, got %s", s.Name)
	}
	if s.Behavior != structs.SessionKeysDelete {
		t.Fatalf("expected behavior %s, got %s", structs.SessionKeysDelete, s.Behavior)
	}
	if s.Namespace != entMeta.Namespace {
		t.Fatalf("expected namespace %s, got %s", entMeta.Namespace, s.Namespace)
	}

	// Do a delete
	arg.Op = structs.SessionDestroy
	arg.Session.ID = out
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify
	_, s, err = state.SessionGet(nil, id, &entMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s != nil {
		t.Fatalf("session should not exist after deletion")
	}
}

func TestSession_List_Namespaced(t *testing.T) {
	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "bar", Address: "127.0.0.1"})

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}
	barMeta := structs.EnterpriseMeta{Namespace: "bar"}

	ids := []string{}
	for i := 0; i < 5; i++ {
		arg := structs.SessionRequest{
			Datacenter: "dc1",
			Op:         structs.SessionCreate,
			Session: structs.Session{
				Node: "bar",
			},
		}

		if i > 2 {
			arg.Session.EnterpriseMeta = fooMeta
		} else {
			arg.Session.EnterpriseMeta = barMeta
		}

		var out string
		if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
		ids = append(ids, out)
	}

	// List all sessions within a namespace
	engReq := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: fooMeta,
	}
	var sessions structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.List", &engReq, &sessions); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(sessions.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got: %d", len(sessions.Sessions))
	}
	for i := 0; i < len(sessions.Sessions); i++ {
		s := sessions.Sessions[i]
		if !lib.StrContains(ids[3:], s.ID) {
			t.Fatalf("missing sessionID %s", s.ID)
		}
		if s.Node != "bar" {
			t.Fatalf("expected node bar, got %s", s.Node)
		}
		if s.Namespace != fooMeta.Namespace {
			t.Fatalf("expected namespace foo, got %s", s.Namespace)
		}
	}

	// List all sessions across all namespaces
	allReq := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
	}
	if err := msgpackrpc.CallWithCodec(codec, "Session.List", &allReq, &sessions); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(sessions.Sessions) != 5 {
		t.Fatalf("expected 5 sessions, got: %d", len(sessions.Sessions))
	}
	for i := 0; i < len(sessions.Sessions); i++ {
		s := sessions.Sessions[i]
		if !lib.StrContains(ids, s.ID) {
			t.Fatalf("missing sessionID %s", s.ID)
		}
		if s.Node != "bar" {
			t.Fatalf("expected node bar, got %s", s.Node)
		}
		if s.Namespace != fooMeta.Namespace && s.Namespace != barMeta.Namespace {
			t.Fatalf("expected namespace foo or bar, got %s", s.Namespace)
		}
	}
}

func TestSession_Renew_Namespaced(t *testing.T) {
	// Timing test, do not run in Parallel
	ttl := 50 * time.Millisecond
	TTL := ttl.String()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.SessionTTLMin = ttl
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "bar", Address: "127.0.0.1"})

	ids := []string{}
	entMeta := structs.EnterpriseMeta{Namespace: "foo"}
	for i := 0; i < 3; i++ {
		arg := structs.SessionRequest{
			Datacenter: "dc1",
			Op:         structs.SessionCreate,
			Session: structs.Session{
				Node:           "bar",
				TTL:            TTL,
				EnterpriseMeta: entMeta,
			},
		}
		if i == 3 {
			arg.Session.Namespace = "default"
		}

		var out string
		if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
		ids = append(ids, out)
	}

	// basic validation, all registered namespaces should be present
	req := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: entMeta,
	}
	var sessions structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.List", &req, &sessions); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(sessions.Sessions) != 3 {
		t.Fatalf("session count mismatch, expected 3, got %d", len(sessions.Sessions))
	}
	for _, s := range sessions.Sessions {
		if s.TTL != TTL {
			t.Fatalf("expected TTL %s, got %v", TTL, s.TTL)
		}
	}

	// Sleep for time shorter than internal destroy ttl
	time.Sleep(ttl * structs.SessionTTLMultiplier / 2)

	// renew 1 session
	// one session will have a fresh timer and the other two will be more than halfway to being expired
	renewReq := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		SessionID:      ids[0],
		EnterpriseMeta: entMeta,
	}
	var renewed structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.Renew", &renewReq, &renewed); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(renewed.Sessions) != 1 {
		t.Fatalf("expected 1 renewed, got: %d", len(renewed.Sessions))
	}

	s := renewed.Sessions[0]
	if !lib.StrContains(ids, s.ID) {
		t.Fatalf("missing sessionID %s", s.ID)
	}
	if s.Node != "bar" {
		t.Fatalf("expected node bar, got %s", s.Node)
	}
	if s.Namespace != entMeta.Namespace {
		t.Fatalf("expected namespace foo, got %s", s.Namespace)
	}

	// now sleep for 2/3 the internal destroy TTL time for renewed sessions
	// which is more than the internal destroy TTL time for the non-renewed sessions
	// the only remaining session should be the one that was renewed
	time.Sleep((ttl * structs.SessionTTLMultiplier) * 2.0 / 3.0)

	allReq := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
	}
	var all structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.List", &allReq, &all); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		if len(all.Sessions) != 1 {
			r.Fatalf("session count mismatch, expected 1, got %d", len(all.Sessions))
		}
	})

	s = all.Sessions[0]
	if !lib.StrContains(ids, s.ID) {
		t.Fatalf("missing sessionID %s", s.ID)
	}
	if s.Node != "bar" {
		t.Fatalf("expected node bar, got %s", s.Node)
	}
	if s.Namespace != entMeta.Namespace {
		t.Fatalf("expected namespace foo, got %s", s.Namespace)
	}
	if s.TTL != TTL {
		t.Fatalf("expected TTL %s, got %v", TTL, s.TTL)
	}
}

func TestSession_NodeSessions_Namespaced(t *testing.T) {
	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1)

	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "bar", Address: "127.0.0.1"})

	ids := []string{}
	entMeta := structs.EnterpriseMeta{Namespace: "foo"}
	for i := 0; i < 10; i++ {
		arg := structs.SessionRequest{
			Datacenter: "dc1",
			Op:         structs.SessionCreate,
			Session: structs.Session{
				Node:           "bar",
				EnterpriseMeta: entMeta,
			},
		}
		if i%2 == 0 {
			arg.Session.Namespace = agentpb.NamespaceDefaultName
		}

		var out string
		if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
			t.Fatalf("err: %v", err)
		}
		ids = append(ids, out)
	}

	// Query a single namespace, and half the sessions should be listed
	req := structs.NodeSpecificRequest{
		Datacenter:     "dc1",
		Node:           "bar",
		EnterpriseMeta: entMeta,
	}
	var sessions structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.NodeSessions", &req, &sessions); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(sessions.Sessions) != 5 {
		t.Fatalf("expected 5 sessions, got %d", len(sessions.Sessions))
	}
	for i := 0; i < len(sessions.Sessions); i++ {
		s := sessions.Sessions[i]
		if !lib.StrContains(ids, s.ID) {
			t.Fatalf("missing sessionID %s", s.ID)
		}
		if s.Node != "bar" {
			t.Fatalf("expected node baz, got %s", s.Node)
		}
		if s.Namespace != entMeta.Namespace {
			t.Fatalf("expected namespace foo, got %s", s.Namespace)
		}
	}

	// Query all namespaces, and all sessions should be listed
	req = structs.NodeSpecificRequest{
		Datacenter:     "dc1",
		Node:           "bar",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
	}
	if err := msgpackrpc.CallWithCodec(codec, "Session.NodeSessions", &req, &sessions); err != nil {
		t.Fatalf("err: %v", err)
	}

	if len(sessions.Sessions) != 10 {
		t.Fatalf("expected 10 sessions, got %d", len(sessions.Sessions))
	}
	for i := 0; i < len(sessions.Sessions); i++ {
		s := sessions.Sessions[i]
		if !lib.StrContains(ids, s.ID) {
			t.Fatalf("missing sessionID %s", s.ID)
		}
		if s.Node != "bar" {
			t.Fatalf("expected node bar, got %s", s.Node)
		}
		if s.Namespace != entMeta.Namespace && s.Namespace != agentpb.NamespaceDefaultName {
			t.Fatalf("expected namespace foo, got %s", s.Namespace)
		}
	}
}
