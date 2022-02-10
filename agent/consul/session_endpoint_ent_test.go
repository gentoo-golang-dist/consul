//go:build consulent
// +build consulent

package consul

import (
	"os"
	"reflect"
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib/stringslice"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func TestSession_ApplyGet_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

	// Just add a node
	if err := s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Register node and service checks to attach to session
	entMeta := structs.EnterpriseMeta{Namespace: "foo"}
	svcReq := structs.RegisterRequest{
		Datacenter: "dc1",
		Node:       "foo",
		Address:    "127.0.0.1",
		Service: &structs.NodeService{
			Service:        "db",
			Tags:           []string{"primary"},
			Port:           8000,
			EnterpriseMeta: entMeta,
		},
		Checks: structs.HealthChecks{
			&structs.HealthCheck{
				Node:    "foo",
				CheckID: "node-check",
				Status:  api.HealthPassing,
			},
			&structs.HealthCheck{
				CheckID:        types.CheckID("db-check"),
				ServiceID:      "db",
				EnterpriseMeta: entMeta,
				Status:         api.HealthPassing,
			},
		},
	}

	var svcResp struct{}
	err := msgpackrpc.CallWithCodec(codec, "Catalog.Register", &svcReq, &svcResp)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Register session with existing node/service checks
	sessReq := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node:           "foo",
			Name:           "my-session",
			NodeChecks:     []string{"node-check"},
			ServiceChecks:  []structs.ServiceCheck{{ID: "db-check", Namespace: entMeta.Namespace}},
			EnterpriseMeta: entMeta,
		},
	}
	var sessResp string
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &sessReq, &sessResp); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Verify session is visible
	state := s1.fsm.State()
	_, s, err := state.SessionGet(nil, sessResp, &sessReq.Session.EnterpriseMeta)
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
	if !reflect.DeepEqual(sessReq.Session.NodeChecks, s.NodeChecks) {
		t.Fatalf("expected checks: %+v, got %+v", sessReq.Session.NodeChecks, s.NodeChecks)
	}
	if !reflect.DeepEqual(sessReq.Session.ServiceChecks, s.ServiceChecks) {
		t.Fatalf("expected checks: %+v, got %+v", sessReq.Session.ServiceChecks, s.ServiceChecks)
	}
}

func TestSession_DeleteApply_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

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
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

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
		if !stringslice.Contains(ids[3:], s.ID) {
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
		if !stringslice.Contains(ids, s.ID) {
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
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// Timing test, do not run in Parallel
	ttl := 100 * time.Millisecond
	TTL := ttl.String()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.SessionTTLMin = ttl
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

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
	if !stringslice.Contains(ids, s.ID) {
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
	if !stringslice.Contains(ids, s.ID) {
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
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	insertTestNamespaces(t, s1, "")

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
			arg.Session.Namespace = pbnamespace.DefaultName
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
		if !stringslice.Contains(ids, s.ID) {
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
		if !stringslice.Contains(ids, s.ID) {
			t.Fatalf("missing sessionID %s", s.ID)
		}
		if s.Node != "bar" {
			t.Fatalf("expected node bar, got %s", s.Node)
		}
		if s.Namespace != entMeta.Namespace && s.Namespace != pbnamespace.DefaultName {
			t.Fatalf("expected namespace foo, got %s", s.Namespace)
		}
	}
}

func TestSession_Apply_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	// Session is "foo" because what we are actually entering is the node-name
	var testDefaultNSRule = `
namespace "default" {
	session "foo" {
		policy = "write"
	}
}
`
	defaultToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testDefaultNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	var testFooNSRule = `
namespace "foo" {
	session "foo" {
		policy = "write"
	}
}
`
	fooToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testFooNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Add a node directly
	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"})

	// Try to create session with a token for the wrong namespace
	arg := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node: "foo",
			Name: "my-session",
			EnterpriseMeta: structs.EnterpriseMeta{
				Namespace: "foo",
			},
		},
		WriteRequest: structs.WriteRequest{
			Token: defaultToken.SecretID,
		},
	}
	var id string
	err = msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &id)
	if !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	arg.WriteRequest.Token = fooToken.SecretID
	err = msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &id)
	if acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Do a delete on the first session with the wrong token and it should fail
	arg.Op = structs.SessionDestroy
	arg.Token = defaultToken.SecretID
	arg.Session.ID = id

	var out string
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); !acl.IsErrPermissionDenied(err) {
		t.Fatalf("err: %v", err)
	}

	// Now set the right token and it should go through
	arg.Token = fooToken.SecretID
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestSession_Get_List_NodeSessions_ACLFilter_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	var testFooNSRule = `
namespace "foo" {
	session "foo" {
		policy = "read"
	}
}
`
	fooToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testFooNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create a node
	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"})
	arg := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node: "foo",
			Name: "my-session",
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	// Create a session in default and foo  namespaces
	var defaultID string
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &defaultID); err != nil {
		t.Fatalf("err: %v", err)
	}

	var fooID string
	arg.Session.EnterpriseMeta = structs.EnterpriseMeta{Namespace: "foo"}
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &fooID); err != nil {
		t.Fatalf("err: %v", err)
	}

	//  Perform read operation in foo ns
	getR := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		SessionID:      fooID,
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
	}
	{
		var sessions structs.IndexedSessions
		if err := msgpackrpc.CallWithCodec(codec, "Session.Get", &getR, &sessions); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(sessions.Sessions) != 1 {
			t.Fatalf("bad: %v", sessions.Sessions)
		}
		if sessions.Sessions[0].ID != fooID {
			t.Fatalf("bad id: %s", sessions.Sessions[0].ID)
		}
		if sessions.Sessions[0].Namespace != "foo" {
			t.Fatalf("bad Namespace: %s", sessions.Sessions[0].Namespace)
		}
	}

	//  Session and node list operations with wildcard namespace should only return session in foo ns
	listR := structs.SessionSpecificRequest{
		Datacenter:     "dc1",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
	}
	{
		var sessions structs.IndexedSessions
		if err := msgpackrpc.CallWithCodec(codec, "Session.List", &listR, &sessions); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(sessions.Sessions) != 1 {
			t.Fatalf("bad: %v", sessions.Sessions)
		}
		if sessions.Sessions[0].ID != fooID {
			t.Fatalf("bad id: %s", sessions.Sessions[0].ID)
		}
		if sessions.Sessions[0].Namespace != "foo" {
			t.Fatalf("bad Namespace: %s", sessions.Sessions[0].Namespace)
		}
	}
	nodeR := structs.NodeSpecificRequest{
		Datacenter:     "dc1",
		Node:           "foo",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "*"},
		QueryOptions:   structs.QueryOptions{Token: fooToken.SecretID},
	}
	{
		var sessions structs.IndexedSessions
		if err := msgpackrpc.CallWithCodec(codec, "Session.NodeSessions", &nodeR, &sessions); err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(sessions.Sessions) != 1 {
			t.Fatalf("bad: %v", sessions.Sessions)
		}
		if sessions.Sessions[0].ID != fooID {
			t.Fatalf("bad id: %s", sessions.Sessions[0].ID)
		}
		if sessions.Sessions[0].Namespace != "foo" {
			t.Fatalf("bad Namespace: %s", sessions.Sessions[0].Namespace)
		}
	}
}

func TestSession_Renew_ACLDeny_Namespaced(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = "root"
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForTestAgent(t, s1.RPC, "dc1", testrpc.WithToken("root"))
	insertTestNamespaces(t, s1, "")

	var testFooNSRule = `
namespace "foo" {
	session "foo" {
		policy = "read"
	}
}
`
	fooToken, err := upsertTestTokenWithPolicyRules(codec, "root", "dc1", testFooNSRule)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Add a node.
	s1.fsm.State().EnsureNode(1, &structs.Node{Node: "foo", Address: "127.0.0.1"})

	arg := structs.SessionRequest{
		Datacenter: "dc1",
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Node:           "foo",
			Name:           "my-session",
			EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
		},
		WriteRequest: structs.WriteRequest{Token: "root"},
	}

	// Create a session in foo ns
	var fooID string
	arg.Session.EnterpriseMeta = structs.EnterpriseMeta{Namespace: "foo"}
	if err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &arg, &fooID); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Renew without token should fail
	renewR := structs.SessionSpecificRequest{
		Datacenter: "dc1",
		SessionID:  fooID,
	}
	var session structs.IndexedSessions
	if err := msgpackrpc.CallWithCodec(codec, "Session.Renew", &renewR, &session); err != nil {
		t.Fatalf("err: %v", err)
	}

	// With token it should succeed
	renewR.Token = fooToken.SecretID
	if err := msgpackrpc.CallWithCodec(codec, "Session.Renew", &renewR, &session); err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestSessions_Enterprise_InferNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	initialManagementToken := "4c24fa41-31e6-4088-b93e-4d4b0049e005"

	dir, srv := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = initialManagementToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
	})

	defer os.RemoveAll(dir)
	defer srv.Shutdown()

	codec := rpcClient(t, srv)

	defer codec.Close()

	testrpc.WaitForLeader(t, srv.RPC, "dc1", testrpc.WithToken(initialManagementToken))
	waitForLeaderEstablishment(t, srv)

	_, err := upsertTestCustomizedNamespace(codec, initialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	fooToken, err := upsertTestToken(codec, initialManagementToken, "dc1", func(token *structs.ACLToken) {
		token.Namespace = "foo"
		token.Policies = []structs.ACLTokenPolicyLink{
			{Name: "namespace-management"},
		}
	})
	require.NoError(t, err)

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	var sessionID string

	t.Run("Apply", func(t *testing.T) {
		request := structs.SessionRequest{
			Datacenter: "dc1",
			Op:         structs.SessionCreate,
			Session: structs.Session{
				Node: srv.config.NodeName,
				Name: "infer",
				TTL:  "20s",
			},
			WriteRequest: structs.WriteRequest{Token: fooToken.SecretID},
		}

		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Session.Apply", &request, &sessionID))

		_, sess, err := srv.fsm.State().SessionGet(nil, sessionID, &fooMeta)
		require.NoError(t, err)
		require.NotNil(t, sess)
		require.Equal(t, "foo", sess.Namespace)
	})

	t.Run("Get", func(t *testing.T) {
		request := structs.SessionSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			SessionID:    sessionID,
		}

		var out structs.IndexedSessions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Session.Get", &request, &out))
		require.Len(t, out.Sessions, 1, "Sessions: %+v", out.Sessions)
		require.Equal(t, "infer", out.Sessions[0].Name)
		require.Equal(t, "foo", out.Sessions[0].EnterpriseMeta.Namespace)
	})

	t.Run("List", func(t *testing.T) {
		request := structs.SessionSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
		}

		var out structs.IndexedSessions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Session.List", &request, &out))
		require.Len(t, out.Sessions, 1, "Sessions: %+v", out.Sessions)
		require.Equal(t, "infer", out.Sessions[0].Name)
		require.Equal(t, "foo", out.Sessions[0].EnterpriseMeta.Namespace)
	})

	t.Run("NodeSessions", func(t *testing.T) {
		request := structs.NodeSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			Node:         srv.config.NodeName,
		}

		var out structs.IndexedSessions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Session.NodeSessions", &request, &out))
		require.Len(t, out.Sessions, 1, "Sessions: %+v", out.Sessions)
		require.Equal(t, "infer", out.Sessions[0].Name)
		require.Equal(t, "foo", out.Sessions[0].EnterpriseMeta.Namespace)
	})

	t.Run("Renew", func(t *testing.T) {
		request := structs.SessionSpecificRequest{
			Datacenter:   "dc1",
			QueryOptions: structs.QueryOptions{Token: fooToken.SecretID},
			SessionID:    sessionID,
		}

		var out structs.IndexedSessions
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Session.Renew", &request, &out))
		// the validation here is pretty thin and we are relying on the fact that the Sessions
		// field only gets set when the session was found (meaning that the ent meta was matched)
		require.Len(t, out.Sessions, 1, "Sessions: %+v", out.Sessions)
		require.Equal(t, "infer", out.Sessions[0].Name)
		require.Equal(t, "foo", out.Sessions[0].EnterpriseMeta.Namespace)
	})
}
