//go:build consulent
// +build consulent

package consul

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

// NOTES:
//
// The tests in this file are not meant to be exhaustive of all the possible Txn use cases.
// Instead they are meant to test enough to ensure that the namespace/ent meta for each
// type is respected and produces the desired behavior.

func TestTxn_Enterprise_CheckNotExists(t *testing.T) {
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

	err := upsertTestNamespace(codec, "", "dc1", "foo", nil)
	require.NoError(t, err)
	err = upsertTestNamespace(codec, "", "dc1", "bar", nil)
	require.NoError(t, err)

	apply := func(arg *structs.TxnRequest) (*structs.TxnResponse, error) {
		out := new(structs.TxnResponse)
		err := msgpackrpc.CallWithCodec(codec, "Txn.Apply", arg, out)
		return out, err
	}

	checkKeyNotExists := &structs.TxnRequest{
		Datacenter: "dc1",
		Ops: structs.TxnOps{
			{
				KV: &structs.TxnKVOp{
					Verb:   api.KVCheckNotExists,
					DirEnt: structs.DirEntry{Key: "test", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("bar")},
				},
			},
		},
	}

	checkKeyExists := &structs.TxnRequest{
		Datacenter: "dc1",
		Ops: structs.TxnOps{
			{
				KV: &structs.TxnKVOp{
					Verb:   api.KVCheckNotExists,
					DirEnt: structs.DirEntry{Key: "test", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo")},
				},
			},
		},
	}

	createKey := &structs.TxnRequest{
		Datacenter: "dc1",
		Ops: structs.TxnOps{
			{
				KV: &structs.TxnKVOp{
					Verb:   api.KVSet,
					DirEnt: structs.DirEntry{Key: "test", EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("foo")},
				},
			},
		},
	}

	if _, err := apply(createKey); err != nil {
		t.Fatalf("creating new key failed: %s", err)
	}

	if _, err := apply(checkKeyNotExists); err != nil {
		t.Fatalf("testing for non-existent key failed: %s", err)
	}

	if _, err := apply(checkKeyExists); err != nil {
		t.Fatalf("testing for non-existent key failed: %s", err)
	}
}

func TestTxn_Apply_Enterprise(t *testing.T) {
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

	err := upsertTestNamespace(codec, "", "dc1", "foo", nil)
	require.NoError(t, err)
	err = upsertTestNamespace(codec, "", "dc1", "bar", nil)
	require.NoError(t, err)

	fooMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
	barMeta := structs.NewEnterpriseMetaInDefaultPartition("bar")

	// Do a super basic request. The state store test covers the details so
	// we just need to be sure that the transaction is sent correctly and
	// the results are converted appropriately.
	arg := structs.TxnRequest{
		Datacenter: "dc1",
		Ops: structs.TxnOps{
			&structs.TxnOp{
				KV: &structs.TxnKVOp{
					Verb: api.KVSet,
					DirEnt: structs.DirEntry{
						Key:            "test",
						Flags:          42,
						Value:          []byte("test"),
						EnterpriseMeta: barMeta,
					},
				},
			},
			&structs.TxnOp{
				KV: &structs.TxnKVOp{
					Verb: api.KVGet,
					DirEnt: structs.DirEntry{
						Key:            "test",
						EnterpriseMeta: barMeta,
					},
				},
			},
			&structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:      types.NodeID(testNodeID),
						Node:    "foo",
						Address: "127.0.0.1",
					},
				},
			},
			&structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeGet,
					Node: structs.Node{
						ID:   types.NodeID(testNodeID),
						Node: "foo",
					},
				},
			},
			&structs.TxnOp{
				Service: &structs.TxnServiceOp{
					Verb: api.ServiceSet,
					Node: "foo",
					Service: structs.NodeService{
						ID:             "svc-foo",
						Service:        "svc-foo",
						Address:        "1.1.1.1",
						EnterpriseMeta: fooMeta,
					},
				},
			},
			&structs.TxnOp{
				Service: &structs.TxnServiceOp{
					Verb: api.ServiceGet,
					Node: "foo",
					Service: structs.NodeService{
						ID:             "svc-foo",
						Service:        "svc-foo",
						EnterpriseMeta: fooMeta,
					},
				},
			},
			&structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckSet,
					Check: structs.HealthCheck{
						Node:           "foo",
						ServiceID:      "svc-foo",
						ServiceName:    "svc-foo",
						CheckID:        types.CheckID("check-foo"),
						Name:           "test",
						Status:         "passing",
						EnterpriseMeta: fooMeta,
					},
				},
			},
			&structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckGet,
					Check: structs.HealthCheck{
						Node:           "foo",
						ServiceID:      "svc-foo",
						ServiceName:    "svc-foo",
						CheckID:        types.CheckID("check-foo"),
						Name:           "test",
						EnterpriseMeta: fooMeta,
					},
				},
			},
		},
	}
	var out structs.TxnResponse
	if err := msgpackrpc.CallWithCodec(codec, "Txn.Apply", &arg, &out); err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(out.Errors) != 0 {
		t.Fatalf("errs: %v", out.Errors)
	}

	// Verify the state store directly.
	state := s1.fsm.State()
	_, d, err := state.KVSGet(nil, "test", &barMeta)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if d == nil {
		t.Fatalf("should not be nil")
	}
	if d.Flags != 42 ||
		!bytes.Equal(d.Value, []byte("test")) {
		t.Fatalf("bad: %v", d)
	}

	_, n, err := state.GetNode("foo", &fooMeta, "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if n.Node != "foo" || n.Address != "127.0.0.1" {
		t.Fatalf("bad: %v", err)
	}

	_, s, err := state.NodeService(nil, "foo", "svc-foo", &fooMeta, "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if s.ID != "svc-foo" || s.Address != "1.1.1.1" {
		t.Fatalf("bad: %v", err)
	}

	_, c, err := state.NodeCheck("foo", types.CheckID("check-foo"), &fooMeta, "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if c.CheckID != "check-foo" || c.Status != "passing" || c.Name != "test" {
		t.Fatalf("bad: %v", err)
	}

	// Verify the transaction's return value.
	expected := structs.TxnResponse{
		Results: structs.TxnResults{
			&structs.TxnResult{
				KV: &structs.DirEntry{
					Key:   "test",
					Flags: 42,
					Value: nil,
					RaftIndex: structs.RaftIndex{
						CreateIndex: d.CreateIndex,
						ModifyIndex: d.ModifyIndex,
					},
					EnterpriseMeta: d.EnterpriseMeta,
				},
			},
			&structs.TxnResult{
				KV: &structs.DirEntry{
					Key:   "test",
					Flags: 42,
					Value: []byte("test"),
					RaftIndex: structs.RaftIndex{
						CreateIndex: d.CreateIndex,
						ModifyIndex: d.ModifyIndex,
					},
					EnterpriseMeta: d.EnterpriseMeta,
				},
			},
			&structs.TxnResult{
				Node: n,
			},
			&structs.TxnResult{
				Node: n,
			},
			&structs.TxnResult{
				Service: s,
			},
			&structs.TxnResult{
				Service: s,
			},
			&structs.TxnResult{
				Check: c,
			},
			&structs.TxnResult{
				Check: c,
			},
		},
	}
	require.Equal(t, expected, out)
}

func TestTxn_Apply_Enterprise_ACL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	// START SETUP

	_, srv, codec := testACLServerWithConfig(t, nil, false)
	waitForLeaderEstablishment(t, srv)

	// insert east and west partitions
	insertTestPartitions(t, srv)
	// insert foo and bar namespaces in each partition
	insertTestNamespaces(t, srv, "")
	insertTestNamespaces(t, srv, "east")
	insertTestNamespaces(t, srv, "west")

	// Register some nodes.
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node1", "default", nil))
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node-east", "east", nil))
	require.NoError(t, upsertTestNode(codec, TestDefaultInitialManagementToken, "dc1", "node-west", "west", nil))

	// END SETUP

	makeToken := func(t *testing.T, rules string) string {
		t.Helper()
		token, err := upsertTestTokenWithPolicyRules(codec, TestDefaultInitialManagementToken, "dc1", rules)
		require.NoError(t, err)
		return token.SecretID
	}

	type testcase struct {
		name  string
		token string
		txnOp *structs.TxnOp
		deny  bool
	}
	run := func(t *testing.T, tc testcase) {
		req := structs.TxnRequest{
			Datacenter: "dc1",
			Ops: structs.TxnOps{
				tc.txnOp,
			},
		}
		req.Token = tc.token

		var out structs.TxnResponse
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Txn.Apply", &req, &out))
		if tc.deny {
			require.Len(t, out.Errors, 1, "expected 1 error")
			require.Contains(t, out.Errors[0].Error(), acl.ErrPermissionDenied.Error())
		} else {
			require.Len(t, out.Errors, 0, "expected 0 errors")
		}
	}
	tcs := []testcase{
		{
			name:  "NodeSet with no token fails",
			token: "",
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "east1",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: true,
		},
		{
			name: "NodeSet with default partition write token denied",
			token: makeToken(t, `
				node_prefix "" {
					policy = "write"
				}
				`),
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "foo",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: true,
		},
		{
			name: "NodeSet with east partition read token denied",
			token: makeToken(t, `
				partition "east" {
					node_prefix "" {
						policy = "read"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "foo",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: true,
		},
		{
			name: "NodeSet with east partition write token succeeds",
			token: makeToken(t, `
				partition "east" {
					node_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "foo",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: false,
		},
		{
			name: "NodeSet with west partition token denied",
			token: makeToken(t, `
				partition "west" {
					node_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "foo",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: true,
		},
		{
			name: "NodeSet with partition_prefix can write",
			token: makeToken(t, `
				partition_prefix "" {
					node_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Node: &structs.TxnNodeOp{
					Verb: api.NodeSet,
					Node: structs.Node{
						ID:        types.NodeID(testNodeID),
						Node:      "foo",
						Address:   "127.0.0.1",
						Partition: "east",
					},
				},
			},
			deny: false,
		},
		{
			name:  "CheckSet with no token fails",
			token: "",
			txnOp: &structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckSet,
					Check: structs.HealthCheck{
						Node:        "foo",
						ServiceID:   "svc-foo",
						ServiceName: "svc-foo",
						CheckID:     types.CheckID("check-foo"),
						Name:        "test",
						Status:      "passing",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "east",
						},
					},
				},
			},
			deny: true,
		},
		{
			name: "CheckSet with east partition write token succeeds",
			token: makeToken(t, `
				partition "east" {
					node_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckSet,
					Check: structs.HealthCheck{
						Node:      "node-east",
						ServiceID: "", // leave blank for node-level check
						CheckID:   types.CheckID("check-foo"),
						Name:      "test",
						Status:    "passing",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "east",
						},
					},
				},
			},
			deny: false,
		},
		{
			name: "CheckSet cannot write to service with node policy",
			token: makeToken(t, `
				partition "east" {
					node_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckSet,
					Check: structs.HealthCheck{
						Node:      "node-east",
						ServiceID: "svc-1", // service-level check
						CheckID:   types.CheckID("check-foo"),
						Name:      "test",
						Status:    "passing",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "east",
						},
					},
				},
			},
			deny: true,
		},
		{
			name: "CheckSet cannot write to node with service policy",
			token: makeToken(t, `
				partition "east" {
					service_prefix "" {
						policy = "write"
					}
				}
				`),
			txnOp: &structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb: api.CheckSet,
					Check: structs.HealthCheck{
						Node:      "node-east",
						ServiceID: "", // leave blank for node-level check
						CheckID:   types.CheckID("check-foo"),
						Name:      "test",
						Status:    "passing",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "east",
						},
					},
				},
			},
			deny: true,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
