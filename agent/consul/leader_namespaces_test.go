//go:build consulent
// +build consulent

package consul

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/rpc"
	"os"
	"testing"
	"time"

	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
)

// TODO - we should move these upsert helpers from the various files they live in into some common place
func upsertTestDirEntry(codec rpc.ClientCodec, secret string, datacenter string, modify func(entry *structs.DirEntry)) (*structs.DirEntry, error) {
	req := structs.KVSRequest{
		Datacenter: datacenter,
		Op:         api.KVSet,
		DirEnt: structs.DirEntry{
			Key:   "foo",
			Value: []byte("bar"),
		},
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req.DirEnt)
	}

	var out bool

	err := msgpackrpc.CallWithCodec(codec, "KVS.Apply", &req, &out)
	if err != nil {
		return nil, err
	}

	return &req.DirEnt, nil
}

// TODO - we should move these upsert helpers from the various files they live in into some common place
func upsertTestSession(codec rpc.ClientCodec, secret string, datacenter string, modify func(*structs.Session)) (*structs.Session, error) {
	req := structs.SessionRequest{
		Datacenter: datacenter,
		Op:         structs.SessionCreate,
		Session: structs.Session{
			Name:     "foo",
			Node:     "testSessionNode",
			Behavior: structs.SessionKeysRelease,
		},
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(&req.Session)
	}

	var out string

	err := msgpackrpc.CallWithCodec(codec, "Session.Apply", &req, &out)
	if err != nil {
		return nil, err
	}

	req.Session.ID = out

	return &req.Session, nil
}

// TODO - we should move these upsert helpers from the various files they live in into some common place
func upsertTestConfigEntry(codec rpc.ClientCodec, secret string, datacenter string, kind string, modify func(structs.ConfigEntry)) (structs.ConfigEntry, error) {
	entry, err := structs.MakeConfigEntry(kind, "foo")
	if err != nil {
		return nil, err
	}

	req := structs.ConfigEntryRequest{
		Op:           structs.ConfigEntryUpsert,
		Datacenter:   datacenter,
		Entry:        entry,
		WriteRequest: structs.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(entry)
	}

	var reply bool

	err = msgpackrpc.CallWithCodec(codec, "ConfigEntry.Apply", &req, &reply)
	if err != nil {
		return nil, err
	}

	return entry, nil
}

func TestLeader_CreateDefaultNamespace(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Build = "1.7.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: pbnamespace.DefaultName})

	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, pbnamespace.DefaultName, ns.Name)
	require.Nil(t, ns.ACLs)
}

func TestLeader_DeferredNamespaceDeletion(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	// The primary will be used for editing global data.
	_, s1, codec := testACLServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	}, false)
	waitForLeaderEstablishment(t, s1)

	// The secondary will be used for finalizing global data deletion.
	_, s2, _ := testACLServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Datacenter = "dc2"
		c.Build = "1.7.0"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	}, true)
	waitForLeaderEstablishment(t, s2)

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	// create the namespace
	require.NoError(t, upsertTestNamespace(codec, TestDefaultMasterToken, "dc1", "foo", nil))

	// add 1 resource of every type that is namespaced
	policy, err := upsertTestCustomizedPolicy(codec, TestDefaultMasterToken, "dc1", func(p *structs.ACLPolicy) {
		p.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(codec, TestDefaultMasterToken, "dc1", func(r *structs.ACLRole) {
		r.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	token, err := upsertTestToken(codec, TestDefaultMasterToken, "dc1", func(t *structs.ACLToken) {
		t.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	method, err := upsertTestCustomizedAuthMethod(codec, TestDefaultMasterToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	rule, err := upsertTestCustomizedBindingRule(codec, TestDefaultMasterToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = method.Name
		rule.EnterpriseMeta.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "test-service"
	})
	require.NoError(t, err)

	kv, err := upsertTestDirEntry(codec, TestDefaultMasterToken, "dc1", func(ent *structs.DirEntry) {
		ent.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	// we have to insert a node before the session, service and check but the deferred deletion shouldn't delete this
	svcNode := "test-node"
	err = upsertTestNode(codec, TestDefaultMasterToken, "dc1", svcNode, nil)
	require.NoError(t, err)

	session, err := upsertTestSession(codec, TestDefaultMasterToken, "dc1", func(s *structs.Session) {
		s.Node = svcNode
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	cfg, err := upsertTestConfigEntry(codec, TestDefaultMasterToken, "dc1", structs.ServiceDefaults, func(cfg structs.ConfigEntry) {
		cfg.(*structs.ServiceConfigEntry).EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	svcName := "test-service"
	err = upsertTestService(codec, TestDefaultMasterToken, "dc1", svcName, svcNode, func(s *structs.NodeService) {
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	checkName := "test-check"
	err = upsertTestCheck(codec, TestDefaultMasterToken, "dc1", checkName, svcNode, func(c *structs.HealthCheck) {
		c.ServiceID = svcName
		c.ServiceName = svcName
		c.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	// now delete the namespace
	deleteRequest := pbnamespace.NamespaceDeleteRequest{
		Name:             "foo",
		TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
		WriteRequest:     pbcommon.WriteRequest{Token: TestDefaultMasterToken},
	}
	var ignored struct{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &deleteRequest, &ignored))

	// wait for the namespace to actually be deleted
	retry.Run(t, func(r *retry.R) {
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo"})
		require.NoError(r, err)
		require.Nil(r, ns)
	})

	// ensure that all namespaced resources were deleted
	store := s1.fsm.State()
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	// ensure that the token was deleted
	_, rtoken, err := store.ACLTokenGetByAccessor(nil, token.AccessorID, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rtoken)

	// ensure that the role was deleted
	_, rrole, err := store.ACLRoleGetByID(nil, role.ID, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rrole)

	// ensure that the policy was deleted
	_, rpolicy, err := store.ACLPolicyGetByID(nil, policy.ID, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rpolicy)

	// ensure that the auth method was removed
	_, rmethod, err := store.ACLAuthMethodGetByName(nil, method.Name, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rmethod)

	// ensure that the binding rule was removed
	_, rrule, err := store.ACLBindingRuleGetByID(nil, rule.ID, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rrule)

	// ensure that the kv entry was removed
	_, rkv, err := store.KVSGet(nil, kv.Key, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rkv)

	// ensure that the session was removed
	_, rsession, err := store.SessionGet(nil, session.ID, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rsession)

	// ensure that the config entry was removed
	_, rcfg, err := store.ConfigEntry(nil, cfg.GetKind(), cfg.GetName(), &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rcfg)

	// ensure that the service was removed
	_, rsvc, err := store.NodeService(svcNode, svcName, &fooMeta)
	require.NoError(t, err)
	require.Nil(t, rsvc)

	// ensure that the check was removed
	_, checks, err := store.ChecksInState(nil, api.HealthAny, &fooMeta)
	require.NoError(t, err)
	require.Empty(t, checks)
}

func TestReplication_Namespaces(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()
	_, s1, client := testACLServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	}, false)

	_, s2, _ := testACLServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.Build = "1.7.0"
		c.PrimaryDatacenter = "dc1"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	}, true)

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	// Create some new configuration entries
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceWriteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: pbnamespace.Namespace{
				Name: fmt.Sprintf("ns-%d", i),
			},
			WriteRequest: pbcommon.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	// stop ACL replication in the secondary to prevent the policy and role from being
	// replicated to force the scenario where the ACL policy and role are missing when
	// a ns is replicated
	s2.stopACLReplication()

	policy, err := upsertTestCustomizedPolicy(client, TestDefaultMasterToken, "dc1", nil)
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(client, TestDefaultMasterToken, "dc1", nil)
	require.NoError(t, err)

	// when this ns is replicated the policy and role ids will not exist in the secondary
	// dc. However it should still be inserted as the replication code marks the request
	// as allowing missing policy and role ids.
	args := pbnamespace.NamespaceWriteRequest{
		TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
		Namespace: pbnamespace.Namespace{
			Name: "ns-missing-ids",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []pbacl.ACLLink{
					{
						ID: policy.ID,
					},
				},
				RoleDefaults: []pbacl.ACLLink{
					{
						ID: role.ID,
					},
				},
			},
		},
		WriteRequest: pbcommon.WriteRequest{
			Token: TestDefaultMasterToken,
		},
	}

	var out pbnamespace.Namespace
	require.NoError(t, s1.RPC("Namespace.Write", &args, &out))

	checkSame := func(t *retry.R, expectedNamespaces int) error {
		_, remote, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(t, err)
		_, local, err := s2.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(t, err)

		require.Len(t, local, expectedNamespaces)
		require.Len(t, remote, expectedNamespaces)
		for i, ns := range remote {
			require.Equal(t, ns.Name, local[i].Name)
			require.Equal(t, ns.Description, local[i].Description)
		}
		return nil
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we just created + one with broken acl links
		checkSame(r, 52)
	})

	// Update those namespaces
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceWriteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: pbnamespace.Namespace{
				Name:        fmt.Sprintf("ns-%d", i),
				Description: fmt.Sprintf("ns-%d-desc", i),
			},
			WriteRequest: pbcommon.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we created + one with broken acl links
		checkSame(r, 52)
	})

	// stop deferred deletion
	s1.stopDeferredDeletion()
	s2.stopDeferredDeletion()

	// delete the namespaces
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceDeleteRequest{
			TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Name:             fmt.Sprintf("ns-%d", i),
			WriteRequest: pbcommon.WriteRequest{
				Token: TestDefaultMasterToken,
			},
		}

		var out struct{}
		require.NoError(t, s1.RPC("Namespace.Delete", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r, 52)
		_, local, err := s2.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		deletedCount := 0
		for _, ns := range local {
			if !ns.IsActive() {
				deletedCount++
			}
		}
		require.Equal(r, 50, deletedCount)
	})

	ctx := testutil.TestContext(t)
	s2.startACLReplication(ctx)
	s1.startDeferredDeletion(ctx)
	s2.startDeferredDeletion(ctx)

	retry.Run(t, func(r *retry.R) {
		// all the deleted namespaces should be removed
		checkSame(r, 2)
	})
}

func TestKVSessionDeletion_Namespaces(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	store := s1.fsm.State()

	err := store.NamespaceWrite(42, &pbnamespace.Namespace{Name: "foo"}, false)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	entries := []structs.DirEntry{
		{
			Key:            "foo/bar",
			Value:          []byte("abc"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:            "foo/bar/zop",
			Value:          []byte("def"),
			EnterpriseMeta: fooMeta,
		},
		{
			Key:   "foo/bar",
			Value: []byte("ged"),
		},
		{
			Key:   "other/value",
			Value: []byte("asd"),
		},
		{
			Key:            "zip/zop",
			Value:          []byte("rqe"),
			EnterpriseMeta: fooMeta,
		},
	}

	var idx uint64
	for i := 0; i < len(entries); i++ {
		idx++
		if err := store.KVSSet(idx, &entries[i]); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	// Delete some entries to create tombstones
	idx++
	if err := s1.fsm.State().KVSDelete(idx, "other/value", nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	idx++
	if err := s1.fsm.State().KVSDelete(idx, "foo/bar/zop", &fooMeta); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some sessions
	node := &structs.Node{Node: "node1"}
	if err := store.EnsureNode(idx, node); err != nil {
		t.Fatalf("err: %s", err)
	}

	session1 := testUUID()
	sessions := structs.Sessions{
		&structs.Session{
			ID:       session1,
			Node:     "node1",
			Behavior: structs.SessionKeysDelete,
			TTL:      "1.5s",
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysDelete,
			EnterpriseMeta: fooMeta,
		},
		&structs.Session{
			ID:             testUUID(),
			Node:           "node1",
			Behavior:       structs.SessionKeysRelease,
			LockDelay:      10 * time.Second,
			EnterpriseMeta: fooMeta,
		},
	}
	for i := 0; i < len(sessions); i++ {
		idx++
		if err := store.SessionCreate(idx, sessions[i]); err != nil {
			t.Fatalf("err: %s", err)
		}
	}

	limiter := rate.NewLimiter(s1.config.NamespaceDeletionApplyRate, int(s1.config.NamespaceDeletionApplyRate))

	// Delete the KV entries
	if err := s1.deleteAllKVSInNamespace(context.Background(), limiter, structs.NewEnterpriseMetaInDefaultPartition(fooMeta.Namespace)); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		_, ents, err := store.KVSList(nil, "", &fooMeta)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(ents) != 0 {
			r.Fatalf("expected no entries in foo ns")
		}

		index, ents, err := store.KVSList(nil, "", nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		// Should not pickup tombstone index (7), since Tombstones should get reaped during ns delete
		if index != 6 {
			r.Fatalf("should have gotten table index 6 from KVSList, got %d", index)
		}
		if len(ents) != 1 {
			r.Fatalf("no entries should have been deleted from default ns")
		}
		if ents[0].Key != "foo/bar" {
			r.Fatalf("wrong session found in default ns, expected %s, got %s", session1, ents[0].Key)
		}
	})

	// Delete the sessions next
	if err := s1.deleteAllSessionsInNamespace(context.Background(), limiter, structs.NewEnterpriseMetaInDefaultPartition(fooMeta.Namespace)); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		_, sessions, err := store.SessionList(nil, &fooMeta)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(sessions) != 0 {
			r.Fatalf("expected no sessions in foo ns")
		}

		_, sessions, err = store.SessionList(nil, nil)
		if err != nil {
			r.Fatalf("err: %v", err)
		}
		if len(sessions) != 1 {
			r.Fatalf("no sessions should have been deleted from default ns")
		}
		if sessions[0].ID != session1 {
			r.Fatalf("wrong session found in default ns, expected %s, got %s", session1, sessions[0].ID)
		}
	})
}

func testUUID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Errorf("failed to read random bytes: %v", err))
	}

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%12x",
		buf[0:4],
		buf[4:6],
		buf[6:8],
		buf[8:10],
		buf[10:16])
}

func TestLeader_CreateDefaultPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Build = "1.11.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	_, part, err := s1.fsm.State().PartitionRead(nil, pbpartition.DefaultName)

	require.NoError(t, err)
	require.NotNil(t, part)
	require.Equal(t, pbpartition.DefaultName, part.Name)
}
