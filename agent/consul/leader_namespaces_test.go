//go:build consulent

package consul

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/consul/internal/protoutil"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/internal/resource/demo"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/proto/private/pbacl"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	pbdemov1 "github.com/hashicorp/consul/proto/private/pbdemo/v1"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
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
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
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
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
	}, true)
	waitForLeaderEstablishment(t, s2)

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")
	// wait for the default namespace to be created
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})
	// and replicated
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s2.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})

	dumpDB := testHelperDumpMemDB

	// Dump memdb before we do a bunch of inserts.
	snap1 := dumpDB(t, s1)
	snap2 := dumpDB(t, s2)

	// create the namespace
	require.NoError(t, upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", nil))

	// add 1 resource of every type that is namespaced
	policy, err := upsertTestCustomizedPolicy(codec, TestDefaultInitialManagementToken, "dc1", func(p *structs.ACLPolicy) {
		p.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(codec, TestDefaultInitialManagementToken, "dc1", func(r *structs.ACLRole) {
		r.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	token, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
		t.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	method, err := upsertTestCustomizedAuthMethod(codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	rule, err := upsertTestCustomizedBindingRule(codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = method.Name
		rule.EnterpriseMeta.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "test-service"
	})
	require.NoError(t, err)

	kv, err := upsertTestDirEntry(codec, TestDefaultInitialManagementToken, "dc1", func(ent *structs.DirEntry) {
		ent.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	// we have to insert a node before the session, service and check but the deferred deletion shouldn't delete this
	svcNode := "test-node"
	err = upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "default", nil)
	require.NoError(t, err)

	// create coordinates for those nodes
	err = upsertTestCoordinate(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "default")
	require.NoError(t, err)

	// Wait a while and the coordinate updates should get picked up.
	time.Sleep(3 * s1.config.CoordinateUpdatePeriod)
	retry.Run(t, func(r *retry.R) {
		store := s1.fsm.State()
		_, rcoord, err := store.Coordinate(nil, svcNode, nil)
		require.NoError(r, err)
		require.NotEmpty(r, rcoord)
	})

	session, err := upsertTestSession(codec, TestDefaultInitialManagementToken, "dc1", func(s *structs.Session) {
		s.Node = svcNode
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	cfg, err := upsertTestConfigEntry(codec, TestDefaultInitialManagementToken, "dc1", structs.ServiceDefaults, func(cfg structs.ConfigEntry) {
		cfg.(*structs.ServiceConfigEntry).EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	svcName := "test-service"
	err = upsertTestService(codec, TestDefaultInitialManagementToken, "dc1", svcName, svcNode, "default", func(s *structs.NodeService) {
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	checkName := "test-check"
	err = upsertTestCheck(codec, TestDefaultInitialManagementToken, "dc1", checkName, svcNode, "default", func(c *structs.HealthCheck) {
		c.ServiceID = svcName
		c.ServiceName = svcName
		c.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)

	t.Run("delete namespace in default partition", func(t *testing.T) {
		// now delete the namespace
		deleteRequest := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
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
		fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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
		_, rsvc, err := store.NodeService(nil, svcNode, svcName, &fooMeta, "")
		require.NoError(t, err)
		require.Nil(t, rsvc)

		// ensure that the check was removed
		_, checks, err := store.ChecksInState(nil, api.HealthAny, &fooMeta, "")
		require.NoError(t, err)
		require.Empty(t, checks)

		// ensure the node was not removed
		_, rnode, err := store.GetNode(svcNode, nil, "")
		require.NoError(t, err)
		require.NotNil(t, rnode)

		// ensure the coordinate was not removed
		_, rcoord, err := store.Coordinate(nil, svcNode, nil)
		require.NoError(t, err)
		require.NotEmpty(t, rcoord)
	})

	t.Run("verify that we actually cleaned up all of the parts of memdb that we expected", func(t *testing.T) {
		diffSnap := func(t *testing.T, base, updated map[string][]interface{}) {
			for k := range base {
				if _, ok := updated[k]; !ok {
					t.Errorf("updated database doesn't have table %q", k)
				}
			}
			for k, list := range updated {
				if _, ok := base[k]; !ok {
					t.Errorf("updated database shouldn't have table %q: %v", k, list)
				}
			}

			for k := range base {
				baseItems := base[k]
				updatedItems := updated[k]
				assert.ElementsMatch(t, baseItems, updatedItems)
			}
		}

		t.Run("primary", func(t *testing.T) {
			diffSnap(t, snap1, dumpDB(t, s1))
		})
		t.Run("secondary", func(t *testing.T) {
			diffSnap(t, snap2, dumpDB(t, s2))
		})
	})
}

func TestLeader_DeferredNamespaceDeletion_GraphValidationErrorDuringDeletion(t *testing.T) {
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
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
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
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
	}, true)
	waitForLeaderEstablishment(t, s2)

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")
	// wait for the default namespace to be created
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})
	// and replicated
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s2.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})

	// create the namespace
	require.NoError(t, upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "ns1", nil))

	// create two config entries that will be deleted in the wrong order and not work
	cfg1, err := upsertTestConfigEntry(codec, TestDefaultInitialManagementToken, "dc1",
		structs.ServiceDefaults, func(raw structs.ConfigEntry) {
			cfg := raw.(*structs.ServiceConfigEntry)
			cfg.EnterpriseMeta.Namespace = "ns1"
			cfg.Protocol = "http"
		})
	require.NoError(t, err)

	cfg2, err := upsertTestConfigEntry(codec, TestDefaultInitialManagementToken, "dc1",
		structs.ServiceSplitter, func(raw structs.ConfigEntry) {
			cfg := raw.(*structs.ServiceSplitterConfigEntry)
			cfg.EnterpriseMeta.Namespace = "ns1"
			cfg.Splits = []structs.ServiceSplit{
				{
					Weight: 100,
				},
			}
		})
	require.NoError(t, err)

	waitForEntries := func(t *testing.T, srv *Server) {
		ns1Meta := acl.EnterpriseMeta{Namespace: "ns1"}

		store := srv.fsm.State()
		retry.Run(t, func(r *retry.R) {
			_, rcfg1, err := store.ConfigEntry(nil, cfg1.GetKind(), cfg1.GetName(), &ns1Meta)
			require.NoError(r, err)
			require.NotNil(r, rcfg1)
		})

		retry.Run(t, func(r *retry.R) {
			_, rcfg2, err := store.ConfigEntry(nil, cfg2.GetKind(), cfg2.GetName(), &ns1Meta)
			require.NoError(r, err)
			require.NotNil(r, rcfg2)
		})
	}

	testutil.RunStep(t, "wait for entries to be present on both sides", func(t *testing.T) {
		t.Run("primary", func(t *testing.T) {
			waitForEntries(t, s1)
		})
		t.Run("secondary", func(t *testing.T) {
			waitForEntries(t, s2)
		})
	})

	testutil.RunStep(t, "delete the namespace", func(t *testing.T) {
		deleteRequest := pbnamespace.NamespaceDeleteRequest{
			Name:             "ns1",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		var ignored struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &deleteRequest, &ignored))

		// ensure that all namespaced resources were deleted
		checkServer := func(t *testing.T, srv *Server) {
			// wait for the namespace to actually be deleted
			retry.Run(t, func(r *retry.R) {
				_, ns, err := srv.fsm.State().NamespaceRead(nil, state.Query{Value: "ns1"})
				require.NoError(r, err)
				require.Nil(r, ns)
			})

			ns1Meta := acl.EnterpriseMeta{Namespace: "ns1"}

			store := srv.fsm.State()
			// ensure that the config entries were removed
			_, rcfg1, err := store.ConfigEntry(nil, cfg1.GetKind(), cfg1.GetName(), &ns1Meta)
			require.NoError(t, err)
			require.Nil(t, rcfg1)

			_, rcfg2, err := store.ConfigEntry(nil, cfg2.GetKind(), cfg2.GetName(), &ns1Meta)
			require.NoError(t, err)
			require.Nil(t, rcfg2)
		}

		t.Run("check primary", func(t *testing.T) {
			checkServer(t, s1)
		})
		t.Run("check secondary", func(t *testing.T) {
			checkServer(t, s2)
		})
	})
}

func TestLeader_DeferredNamespaceDeletion_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	_, s1, codec := testACLServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
		c.CoordinateUpdatePeriod = 500 * time.Millisecond
		c.CoordinateUpdateBatchSize = 5
		c.CoordinateUpdateMaxBatches = 2
	}, false)
	waitForLeaderEstablishment(t, s1)

	// wait for the default namespace to be created
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})

	dumpDB := testHelperDumpMemDB

	// Dump memdb before we do a bunch of inserts.
	snap1 := dumpDB(t, s1)

	// Create a partition that we will eventually delete.
	partitionClient := testPartitionClient(t, s1)
	_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
		Partition:    &pbpartition.Partition{Name: "part1"},
		WriteRequest: &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
	})
	require.NoError(t, err)

	// Wait
	retry.Run(t, func(r *retry.R) {
		require.Len(r, s1.gossipPartitions.ListSerfPartitions(), 2)
	})

	// create the namespace
	require.NoError(t, upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", nil))

	// add 1 resource of every type that is namespaced
	policy, err := upsertTestCustomizedPolicy(codec, TestDefaultInitialManagementToken, "dc1", func(p *structs.ACLPolicy) {
		p.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	policyPart, err := upsertTestCustomizedPolicy(codec, TestDefaultInitialManagementToken, "dc1", func(p *structs.ACLPolicy) {
		p.EnterpriseMeta.Namespace = "default"
		p.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(codec, TestDefaultInitialManagementToken, "dc1", func(r *structs.ACLRole) {
		r.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	rolePart, err := upsertTestCustomizedRole(codec, TestDefaultInitialManagementToken, "dc1", func(r *structs.ACLRole) {
		r.EnterpriseMeta.Namespace = "default"
		r.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	token, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
		t.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	tokenPart, err := upsertTestToken(codec, TestDefaultInitialManagementToken, "dc1", func(t *structs.ACLToken) {
		t.EnterpriseMeta.Namespace = "default"
		t.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	method, err := upsertTestCustomizedAuthMethod(codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	methodPart, err := upsertTestCustomizedAuthMethod(codec, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.EnterpriseMeta.Namespace = "default"
		method.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	rule, err := upsertTestCustomizedBindingRule(codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = method.Name
		rule.EnterpriseMeta.Namespace = "foo"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "test-service"
	})
	require.NoError(t, err)
	rulePart, err := upsertTestCustomizedBindingRule(codec, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
		rule.AuthMethod = methodPart.Name
		rule.EnterpriseMeta.Namespace = "default"
		rule.EnterpriseMeta.Partition = "part1"
		rule.BindType = structs.BindingRuleBindTypeService
		rule.BindName = "test-service"
	})
	require.NoError(t, err)

	kv, err := upsertTestDirEntry(codec, TestDefaultInitialManagementToken, "dc1", func(ent *structs.DirEntry) {
		ent.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	kvPart, err := upsertTestDirEntry(codec, TestDefaultInitialManagementToken, "dc1", func(ent *structs.DirEntry) {
		ent.EnterpriseMeta.Namespace = "default"
		ent.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	// we have to insert a node before the session, service and check but the deferred deletion shouldn't delete this
	svcNode := "test-node"
	err = upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "default", nil)
	require.NoError(t, err)
	err = upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "part1", nil)
	require.NoError(t, err)

	// create coordinates for those nodes
	err = upsertTestCoordinate(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "default")
	require.NoError(t, err)
	err = upsertTestCoordinate(codec, TestDefaultInitialManagementToken, "dc1", svcNode, "part1")
	require.NoError(t, err)

	// Wait a while and the coordinate updates should get picked up.
	time.Sleep(3 * s1.config.CoordinateUpdatePeriod)
	retry.Run(t, func(r *retry.R) {
		store := s1.fsm.State()
		{
			_, rcoord, err := store.Coordinate(nil, svcNode, nil)
			require.NoError(r, err)
			require.NotEmpty(r, rcoord)
		}
		{
			_, rcoord, err := store.Coordinate(nil, svcNode, &acl.EnterpriseMeta{Partition: "part1"})
			require.NoError(r, err)
			require.NotEmpty(r, rcoord)
		}
	})

	session, err := upsertTestSession(codec, TestDefaultInitialManagementToken, "dc1", func(s *structs.Session) {
		s.Node = svcNode
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	sessionPart, err := upsertTestSession(codec, TestDefaultInitialManagementToken, "dc1", func(s *structs.Session) {
		s.Node = svcNode
		s.EnterpriseMeta.Namespace = "default"
		s.EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	cfg, err := upsertTestConfigEntry(codec, TestDefaultInitialManagementToken, "dc1", structs.ServiceDefaults, func(cfg structs.ConfigEntry) {
		cfg.(*structs.ServiceConfigEntry).EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	cfgPart, err := upsertTestConfigEntry(codec, TestDefaultInitialManagementToken, "dc1", structs.ServiceDefaults, func(cfg structs.ConfigEntry) {
		cfg.(*structs.ServiceConfigEntry).EnterpriseMeta.Namespace = "default"
		cfg.(*structs.ServiceConfigEntry).EnterpriseMeta.Partition = "part1"
	})
	require.NoError(t, err)

	svcName := "test-service"
	resourceID := upsertTestResources(t, s1.insecureResourceServiceClient, svcName, "default", "foo")

	nodeName := "test-node"
	nodeID := upsertTestResourcePartitionScope(t, s1.insecureResourceServiceClient, nodeName, "part1", "")

	err = upsertTestService(codec, TestDefaultInitialManagementToken, "dc1", svcName, svcNode, "default", func(s *structs.NodeService) {
		s.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	err = upsertTestService(codec, TestDefaultInitialManagementToken, "dc1", svcName, svcNode, "part1", func(s *structs.NodeService) {
		s.EnterpriseMeta.Namespace = "default"
	})
	require.NoError(t, err)

	checkName := "test-check"
	err = upsertTestCheck(codec, TestDefaultInitialManagementToken, "dc1", checkName, svcNode, "default", func(c *structs.HealthCheck) {
		c.ServiceID = svcName
		c.ServiceName = svcName
		c.EnterpriseMeta.Namespace = "foo"
	})
	require.NoError(t, err)
	err = upsertTestCheck(codec, TestDefaultInitialManagementToken, "dc1", checkName, svcNode, "part1", func(c *structs.HealthCheck) {
		c.ServiceID = svcName
		c.ServiceName = svcName
		c.EnterpriseMeta.Namespace = "default"
	})
	require.NoError(t, err)

	testutil.RunStep(t, "delete namespace in default partition", func(t *testing.T) {
		// now delete the namespace
		deleteRequest := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
		}
		var ignored struct{}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &deleteRequest, &ignored))

		// wait for the namespace to actually be deleted
		retry.Run(t, func(r *retry.R) {
			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo"})
			require.NoError(r, err)
			require.Nil(r, ns)
		})

		require.NoError(t, upsertTestNamespace(codec, TestDefaultInitialManagementToken, "dc1", "foo", nil))
		// ensure that all namespaced resources were deleted
		store := s1.fsm.State()
		fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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
		_, rsvc, err := store.NodeService(nil, svcNode, svcName, &fooMeta, "")
		require.NoError(t, err)
		require.Nil(t, rsvc)

		// ensure that the check was removed
		_, checks, err := store.ChecksInState(nil, api.HealthAny, &fooMeta, "")
		require.NoError(t, err)
		require.Empty(t, checks)

		// ensure the node was not removed
		_, rnode, err := store.GetNode(svcNode, nil, "")
		require.NoError(t, err)
		require.NotNil(t, rnode)

		// ensure the coordinate was not removed
		_, rcoord, err := store.Coordinate(nil, svcNode, nil)
		require.NoError(t, err)
		require.NotEmpty(t, rcoord)

		// ensure resource is deleted
		rtest.NewClient(s1.insecureResourceServiceClient).RequireResourceNotFound(t, resourceID)
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &deleteRequest, &ignored))
	})

	testutil.RunStep(t, "delete namespace via deleting partition", func(t *testing.T) {
		// now delete the partition
		_, err := partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name:         "part1",
			WriteRequest: &pbcommon.WriteRequest{Token: TestDefaultInitialManagementToken},
		})
		require.NoError(t, err)

		// wait for the partition to actually be deleted
		retry.Run(t, func(r *retry.R) {
			_, part, err := s1.fsm.State().PartitionRead(nil, "part1")
			require.NoError(r, err)
			require.Nil(r, part)
		})

		// wait for the namespace to actually be deleted
		retry.Run(t, func(r *retry.R) {
			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
				Value:          "default",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
			})
			require.NoError(r, err)
			require.Nil(r, ns)
		})

		// ensure that all namespaced resources were deleted
		store := s1.fsm.State()
		partMeta := acl.EnterpriseMeta{Partition: "part1", Namespace: "default"}

		// ensure that the token was deleted
		_, rtoken, err := store.ACLTokenGetByAccessor(nil, tokenPart.AccessorID, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rtoken)

		// ensure that the role was deleted
		_, rrole, err := store.ACLRoleGetByID(nil, rolePart.ID, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rrole)

		// ensure that the policy was deleted
		_, rpolicy, err := store.ACLPolicyGetByID(nil, policyPart.ID, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rpolicy)

		// ensure that the auth method was removed
		_, rmethod, err := store.ACLAuthMethodGetByName(nil, methodPart.Name, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rmethod)

		// ensure that the binding rule was removed
		_, rrule, err := store.ACLBindingRuleGetByID(nil, rulePart.ID, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rrule)

		// ensure that the kv entry was removed
		_, rkv, err := store.KVSGet(nil, kvPart.Key, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rkv)

		// ensure that the session was removed
		_, rsession, err := store.SessionGet(nil, sessionPart.ID, &partMeta)
		require.NoError(t, err)
		require.Nil(t, rsession)

		// ensure that the config entry was removed
		_, rcfg, err := store.ConfigEntry(nil, cfgPart.GetKind(), cfgPart.GetName(), &partMeta)
		require.NoError(t, err)
		require.Nil(t, rcfg)

		// ensure that the service was removed
		_, rsvc, err := store.NodeService(nil, svcNode, svcName, &partMeta, "")
		require.NoError(t, err)
		require.Nil(t, rsvc)

		// ensure that the check was removed
		_, checks, err := store.ChecksInState(nil, api.HealthAny, &partMeta, "")
		require.NoError(t, err)
		require.Empty(t, checks)

		// ensure the node was removed
		_, rnode, err := store.GetNode(svcNode, &partMeta, "")
		require.NoError(t, err)
		require.Nil(t, rnode)

		// ensure the coordinate was removed
		_, rcoord, err := store.Coordinate(nil, svcNode, &partMeta)
		require.NoError(t, err)
		require.Empty(t, rcoord)

		// ensure resource is deleted
		rtest.NewClient(s1.insecureResourceServiceClient).RequireResourceNotFound(t, nodeID)
	})

	testutil.RunStep(t, "verify that we actually cleaned up all of the parts of memdb that we expected", func(t *testing.T) {
		jd := func(v interface{}) string {
			b, _ := json.Marshal(v)
			return string(b)
		}
		diffSnap := func(t *testing.T, base, updated map[string][]interface{}) {
			for k := range base {
				if _, ok := updated[k]; !ok {
					t.Errorf("updated database doesn't have populated table %q", k)
				}
			}
			for k, list := range updated {
				if _, ok := base[k]; !ok {
					t.Errorf("updated database shouldn't have populated table %q: %s", k, jd(list))
				}
			}

			for k := range base {
				baseItems := base[k]
				updatedItems := updated[k]
				assert.ElementsMatch(t, baseItems, updatedItems)
			}
		}

		t.Run("primary", func(t *testing.T) {
			diffSnap(t, snap1, dumpDB(t, s1))
		})
	})
}

func upsertTestResources(t *testing.T, client pbresource.ResourceServiceClient, serviceName string, ap string, ns string) *pbresource.ID {
	c := rtest.NewClient(client)
	// TODO (dhia): Add more resource types with namespace scope when scope is added
	write := rtest.Resource(pbcatalog.ServiceType, serviceName).
		WithData(t, &pbcatalog.Service{
			Ports: []*pbcatalog.ServicePort{{TargetPort: "http", Protocol: pbcatalog.Protocol_PROTOCOL_HTTP}},
		}).
		WithTenancy(&pbresource.Tenancy{Partition: ap, Namespace: ns, PeerName: "local"}).
		Write(t, c)
	return write.Id
}

func upsertTestResourcePartitionScope(t *testing.T, client pbresource.ResourceServiceClient, name string, ap string, ns string) *pbresource.ID {
	c := rtest.NewClient(client)
	//TODO(dhia): change that to use node when node is scoped correctly.
	res := rtest.Resource(demo.TypeV1RecordLabel, name).
		WithData(t, &pbdemov1.RecordLabel{
			Name: "label1",
		}).
		WithTenancy(&pbresource.Tenancy{Partition: ap, Namespace: ns, PeerName: "local"})
	write := res.
		Write(t, c)
	return write.Id
}

func testHelperDumpMemDB(t *testing.T, srv *Server) map[string][]interface{} {
	snap := make(map[string][]interface{})
	if srv == nil {
		return snap
	}

	require.NoError(t, srv.fsm.State().WalkAllTables(func(table string, item interface{}) bool {
		switch table {
		case
			"autopilot-config",
			"connect-ca-builtin",
			"connect-ca-config",
			"connect-ca-roots",
			"federation-states",
			"system-metadata",
			"usage":
			return true
		case "index":
			return true // we might want to do some light comparison here?
		case "tombstones":
			// TODO(partitions): should we be cleaning up tombstones?
			return true
		case "services":
			svc := item.(*structs.ServiceNode)

			if svc.ServiceID == "consul" &&
				svc.ServiceName == "consul" &&
				svc.PartitionOrDefault() == pbpartition.DefaultName {
				// Exclude the special consul service.
				return true
			}
		case "kind-service-names":
			ksn := item.(*state.KindServiceName)

			if ksn.Service.Name == "consul" &&
				ksn.Service.NamespaceOrDefault() == pbnamespace.DefaultName &&
				ksn.Service.PartitionOrDefault() == pbpartition.DefaultName {
				// Exclude the special consul service.
				return true
			}
		case "checks":
			hc := item.(*structs.HealthCheck)

			if hc.CheckID == "serfHealth" {
				// Exclude anti-entropy checks.
				return true
			}
		case "nodes":
			node := item.(*structs.Node)
			node.RaftIndex = structs.RaftIndex{} // anti-entropy messes with this during the test

			if node.PartitionOrDefault() == pbpartition.DefaultName {
				// Anti-entropy in general makes this tricky, so we'll exclude
				// nodes in the default partition completely.
				return true
			}
		case "coordinates":
			coord := item.(*structs.Coordinate)

			if coord.PartitionOrDefault() == pbpartition.DefaultName {
				// Anti-entropy in general makes this tricky, so we'll exclude
				// nodes in the default partition completely.
				return true
			}
		case "acl-policies":
			policy := item.(*structs.ACLPolicy)
			if _, ok := structs.ACLBuiltinPolicies[policy.ID]; ok {
				return true
			}
		}
		snap[table] = append(snap[table], item)
		return true
	}))
	return snap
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

	// Create some new namespaces
	for i := 0; i < 50; i++ {
		arg := pbnamespace.NamespaceWriteRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: &pbnamespace.Namespace{
				Name: fmt.Sprintf("ns-%d", i),
			},
			WriteRequest: &pbcommon.WriteRequest{
				Token: TestDefaultInitialManagementToken,
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC(context.Background(), "Namespace.Write", &arg, &out))
	}

	// stop ACL replication in the secondary to prevent the policy and role from being
	// replicated to force the scenario where the ACL policy and role are missing when
	// a ns is replicated
	s2.stopACLReplication()

	policy, err := upsertTestCustomizedPolicy(client, TestDefaultInitialManagementToken, "dc1", nil)
	require.NoError(t, err)

	role, err := upsertTestCustomizedRole(client, TestDefaultInitialManagementToken, "dc1", nil)
	require.NoError(t, err)

	// when this ns is replicated the policy and role ids will not exist in the secondary
	// dc. However it should still be inserted as the replication code marks the request
	// as allowing missing policy and role ids.
	args := pbnamespace.NamespaceWriteRequest{
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		Namespace: &pbnamespace.Namespace{
			Name: "ns-missing-ids",
			ACLs: &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{
					{
						ID: policy.ID,
					},
				},
				RoleDefaults: []*pbacl.ACLLink{
					{
						ID: role.ID,
					},
				},
			},
		},
		WriteRequest: &pbcommon.WriteRequest{
			Token: TestDefaultInitialManagementToken,
		},
	}

	var out pbnamespace.Namespace
	require.NoError(t, s1.RPC(context.Background(), "Namespace.Write", &args, &out))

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
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Namespace: &pbnamespace.Namespace{
				Name:        fmt.Sprintf("ns-%d", i),
				Description: fmt.Sprintf("ns-%d-desc", i),
			},
			WriteRequest: &pbcommon.WriteRequest{
				Token: TestDefaultInitialManagementToken,
			},
		}

		out := pbnamespace.Namespace{}
		require.NoError(t, s1.RPC(context.Background(), "Namespace.Write", &arg, &out))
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
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			Name:             fmt.Sprintf("ns-%d", i),
			WriteRequest: &pbcommon.WriteRequest{
				Token: TestDefaultInitialManagementToken,
			},
		}

		var out struct{}
		require.NoError(t, s1.RPC(context.Background(), "Namespace.Delete", &arg, &out))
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
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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

func testPartitionClient(t *testing.T, srv *Server) pbpartition.PartitionServiceClient {
	conn, err := srv.grpcConnPool.ClientConn(srv.config.Datacenter)
	require.NoError(t, err)
	return pbpartition.NewPartitionServiceClient(conn)
}

func TestLeader_TransitionBetweenWANFederationAndPartitioning(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	// Start with a single server and no data so the thing is neutral with
	// respect to our mutually exclusive choices.
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.11.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir1)

	var (
		backgroundHaltingMutex sync.RWMutex
		unlockOnce             sync.Once
	)
	s1.wanFederationPartitionToggleTestingHookFn = func() {
		backgroundHaltingMutex.RLock()
		backgroundHaltingMutex.RUnlock() // nolint:staticcheck // SA2001 is not relevant here
	}

	blockBackgroundThread := func() {
		backgroundHaltingMutex.Lock()
	}
	unblockBackgroundThreadOnce := func() {
		unlockOnce.Do(func() {
			backgroundHaltingMutex.Unlock()
		})
	}

	codec1 := rpcClient(t, s1)
	partitionClient := testPartitionClient(t, s1)

	waitForLeaderEstablishment(t, s1)

	// wait for the default namespace to be created
	retry.Run(t, func(r *retry.R) {
		_, nsList, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(r, err)
		require.Len(r, nsList, 1)
	})

	testutil.RunStep(t, "neutral configuration is neutral", func(t *testing.T) {
		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)
	})

	var areaID types.AreaID
	testutil.RunStep(t, "adding a network area voids partitions from functioning", func(t *testing.T) {
		require.NoError(t, msgpackrpc.CallWithCodec(codec1, "Operator.AreaApply", &structs.AreaRequest{
			Datacenter: "dc1",
			Op:         structs.AreaCreate,
			Area: &structs.Area{
				PeerDatacenter: "dc2",
				RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
			},
		}, &areaID))

		// Wait
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipNetwork.ListAreas(), 1)
		})

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.False(t, canPartition)

		// Partitions mutation won't work.
		_, err = partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "part1"},
		})
		testutil.RequireErrorContains(t, err, `partitions cannot be manipulated while datacenters are WAN federated`)

		_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name: "part1",
		})
		require.NoError(t, err, "partition deletes work when while datacenters are WAN federated")
	})

	testutil.RunStep(t, "removing that area restores neutrality", func(t *testing.T) {
		var reply types.AreaID
		require.NoError(t, msgpackrpc.CallWithCodec(codec1, "Operator.AreaApply", &structs.AreaRequest{
			Datacenter: "dc1",
			Op:         structs.AreaDelete,
			Area: &structs.Area{
				ID: areaID,
			},
		}, &reply))

		// Wait
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipNetwork.ListAreas(), 0)
		})

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)
	})

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Datacenter = "dc2"
		c.Build = "1.11.0"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir2)
	waitForLeaderEstablishment(t, s2)

	testutil.RunStep(t, "traditional serf wan federation voids partitions from functioning", func(t *testing.T) {
		// Try to join.
		joinWAN(t, s2, s1)
		testrpc.WaitForLeader(t, s1.RPC, "dc1")
		testrpc.WaitForLeader(t, s1.RPC, "dc2")

		// wait for the default namespace to be replicated
		retry.Run(t, func(r *retry.R) {
			_, nsList, err := s2.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
			require.NoError(r, err)
			require.Len(r, nsList, 1)
		})

		// Wait for sync
		waitForSystemMetadata(t, s1, structs.SystemMetadataHasWANSerfDatacentersKey, "1")

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.False(t, canPartition)

		// Partitions mutation won't work.
		_, err = partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "part1"},
		})
		testutil.RequireErrorContains(t, err, `partitions cannot be manipulated while datacenters are WAN federated`)

		_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name: "part1",
		})
		require.NoError(t, err, "partition deletes work when while datacenters are WAN federated")
	})

	testutil.RunStep(t, "severing ties with the secondary datacenter restores neutrality", func(t *testing.T) {
		require.NoError(t, s2.Leave())
		require.NoError(t, s2.Shutdown())

		wanNode := s2.config.NodeName + "." + s2.config.Datacenter
		require.NoError(t, s1.RemoveFailedNodeWAN(wanNode, true, nil))

		// Wait for sync
		waitForSystemMetadata(t, s1, structs.SystemMetadataHasWANSerfDatacentersKey, "")

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)
	})

	dir3, s3 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Datacenter = "dc3"
		c.Build = "1.11.0"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir3)
	waitForLeaderEstablishment(t, s3)

	testutil.RunStep(t, "creating a partition voids all WAN stuff from working", func(t *testing.T) {
		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "part1"},
		})
		require.NoError(t, err)

		// Wait
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipPartitions.ListSerfPartitions(), 2)
		})

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.False(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)

		// Areas mutation won't work.
		var ignored types.AreaID
		err = msgpackrpc.CallWithCodec(codec1, "Operator.AreaApply", &structs.AreaRequest{
			Datacenter: "dc1",
			Op:         structs.AreaCreate,
			Area: &structs.Area{
				PeerDatacenter: "dc2",
				RetryJoin:      []string{"127.0.0.1", "127.0.0.2"},
			},
		}, &areaID)
		testutil.RequireErrorContains(t, err, `network areas cannot be manipulated while multiple admin partitions exist`)
		err = msgpackrpc.CallWithCodec(codec1, "Operator.AreaApply", &structs.AreaRequest{
			Datacenter: "dc1",
			Op:         structs.AreaDelete,
			Area: &structs.Area{
				ID: areaID,
			},
		}, &ignored)
		require.NoError(t, err, "network area deletes work when while multiple admin partitions exist")

		// Joining TO a secondary datacenter should fail.
		_, err = s1.JoinWAN([]string{joinAddrWAN(s3)})
		testutil.RequireErrorContains(t, err, `WAN federation is disabled`)

		canJoin, err = state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.False(t, canJoin)

		canPartition, err = state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)
	})

	testutil.RunStep(t, "delete the partition to restore neutrality", func(t *testing.T) {
		_, err := partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name: "part1",
		})
		require.NoError(t, err)

		// Wait
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipPartitions.ListSerfPartitions(), 1)
		})

		state := s1.fsm.State()

		retry.Run(t, func(r *retry.R) {
			// wait for the reaper
			_, found, err := state.PartitionList(nil)
			require.NoError(r, err)
			require.Len(r, found, 1)
		})

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.True(t, canJoin)

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)
	})

	// Simulate the edge case where we create the first partition WHILE there's
	// an in-flight WAN join and both complete.
	//
	// NOTE: This should be the last sub-test in this method.

	// First we force the reactive routine that shuts down the WAN to pause
	// operation to make forced races easier to pull off.
	blockBackgroundThread()
	defer unblockBackgroundThreadOnce()

	testutil.RunStep(t, "test racing to creating a partition and WAN joining", func(t *testing.T) {
		// Do the insert, knowing that the WAN will remain operational.
		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{Name: "part1"},
		})
		require.NoError(t, err)

		// Wait
		retry.Run(t, func(r *retry.R) {
			require.Len(r, s1.gossipPartitions.ListSerfPartitions(), 2)
		})

		state := s1.fsm.State()

		canJoin, err := state.CanJoinDatacenters(nil)
		require.NoError(t, err)
		require.False(t, canJoin) // Technically the state store thinks you can't join anymore.

		canPartition, err := state.CanCreatePartitions(nil)
		require.NoError(t, err)
		require.True(t, canPartition)

		// Force the other part of the race to occur successfully.
		joinWAN(t, s3, s1)
		testrpc.WaitForLeader(t, s1.RPC, "dc1")
		testrpc.WaitForLeader(t, s1.RPC, "dc3")

		// The OTHER background goroutine should kick in.
		retry.Run(t, func(r *retry.R) {
			waitForSystemMetadata(r, s1, structs.SystemMetadataHasWANSerfDatacentersKey, "1")

			// We're still joined and we have one server from dc1 and one from dc3
			requireSerfMembersCount(r, s1.WANMembers(), 2, 2)
		})

		// Now unblock the fixup background routine.
		unblockBackgroundThreadOnce()

		// And wait for things to get fixed.
		retry.Run(t, func(r *retry.R) {
			requireSerfMembersCount(r, s1.WANMembers(), 1, 1)

			waitForSystemMetadata(r, s1, structs.SystemMetadataHasWANSerfDatacentersKey, "")
		})
	})
}

func waitForSystemMetadata(t require.TestingT, srv *Server, key, value string) {
	ws := memdb.NewWatchSet()
	for {
		_, entry, err := srv.fsm.State().SystemMetadataGet(ws, key)
		require.NoError(t, err)

		var gotValue string
		if entry != nil {
			gotValue = entry.Value
		}

		if value == gotValue {
			return
		}

		ws.Watch(time.After(50 * time.Millisecond))
	}
}

func TestLeader_DeferredNamespaceDeletionWithDeleteAtSet(t *testing.T) {
	state := state.NewStateStore(nil)

	var idx uint64

	require.NoError(t, state.PartitionWrite(idx, &pbpartition.Partition{Name: "ap2"}))

	ns1 := pbnamespace.Namespace{Name: "ns1", Partition: "ap2"}
	require.NoError(t, state.NamespaceWrite(idx, &ns1, false))

	ns2 := protoutil.Clone[*pbnamespace.Namespace](&ns1)
	ns2.DeletedAt = timestamppb.Now()
	//write ns with DeletedAt set
	idx++
	require.NoError(t, state.NamespaceWrite(idx, ns2, false))

	CalledDelete := false
	require.NoError(t, MaybeDeleteNamespaces(context.Background(), state, func(ctx context.Context, entMeta acl.EnterpriseMeta) {
		CalledDelete = true
	}))
	require.True(t, CalledDelete)
}

// This test was added to check that the workaround for the bug documented in
// https://github.com/hashicorp/consul-enterprise/pull/7841 behave correctly and
// lead to namespace being deleted without having an entry for it in, NamespaceListDeletionStatus
func TestLeader_DeferredNamespaceDeletionWithDeleteAtSetAfterWrite(t *testing.T) {
	state := state.NewStateStore(nil)

	require.NoError(t, state.PartitionWrite(0, &pbpartition.Partition{Name: "ap2"}))

	ns1 := pbnamespace.Namespace{Name: "ns1", Partition: "ap2", DeletedAt: timestamppb.Now()}
	restore := state.Restore()

	require.NoError(t, restore.Namespace(&ns1))
	require.NoError(t, restore.Commit())
	CalledDelete := false
	require.NoError(t, MaybeDeleteNamespaces(context.Background(), state, func(ctx context.Context, entMeta acl.EnterpriseMeta) {
		CalledDelete = true
	}))
	require.True(t, CalledDelete)
}
