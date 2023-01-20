//go:build consulent
// +build consulent

package consul

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/proto/prototest"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul-net-rpc/net/rpc"
)

const (
	testPolicyOperatorReadID          = "43fed171-ad1d-4d3b-9df3-c99c1c835c37"
	testPolicyOperatorWriteID         = "cddb0821-e720-4411-bbdd-cc62ce417eac"
	testPolicyACLReadID               = "70fe52a1-9e5f-4b66-8885-281a5413a1eb"
	testPolicyACLWriteID              = "a31a7e3b-1b97-49d9-90b2-e36c10277fd0"
	testPolicyACLDenyID               = "e50dddf0-046e-4a1f-989c-828c7fd66e70"
	testPolicyNamespacedServiceReadID = "935ea09d-c644-49ea-9769-0a21655a9bf1"

	testAmbiguousPolicy = "policy"
	testPolicyWestID    = "01773566-6ece-4db3-8ff3-4075fc09e3ca"
	testPolicyEastID    = "fc8470c2-ba2b-4e4a-ab60-61353cb904af"

	testAmbiguousRole = "role"
	testRoleWestID    = "d483c9d5-8d02-45b9-bdf1-fb36320900b6"
	testRoleEastID    = "44c2adb0-6c7a-47c6-be34-00c2c7c7bdc9"

	testRoleReadID  = "5e69a26a-0a77-412b-ba70-fb51f41dc314"
	testRoleWriteID = "1ae79c3a-a4dd-4280-a1c4-8912f38b547c"

	testTokenOperatorReadSecret   = "9a83c138-a0c7-40f1-89fa-6acf9acd78f5"
	testTokenOperatorWriteSecret  = "91f90a41-0840-4afe-b615-68745f9e16c1"
	testTokenACLReadSecret        = "bce83645-c70e-49a1-a5b5-68c500afe255"
	testTokenACLDenySecret        = "fe18f342-402e-465c-83f4-7b6e72115805"
	testTokenNSServiceReadSecret  = "1176f698-fc74-43c1-bff7-266e554d461b"
	testTokenNamespaceWriteSecret = "bce83645-c70e-49a1-a5b5-68c500afe233"

	testNamespaceRootToken = "a3482482-7cb1-416f-918d-e029f470f01f"
)

func upsertTestNamespace(codec rpc.ClientCodec, secret string, datacenter string, name string, modify func(ns *pbnamespace.Namespace)) error {
	arg := pbnamespace.NamespaceWriteRequest{
		Namespace: &pbnamespace.Namespace{
			Name: name,
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: datacenter},
		WriteRequest:     &pbcommon.WriteRequest{Token: secret},
	}

	if modify != nil {
		modify(arg.Namespace)
	}

	var out pbnamespace.Namespace
	return msgpackrpc.CallWithCodec(codec, "Namespace.Write", &arg, &out)
}

func insertTestNamespaceACLResources(t *testing.T, srv *Server) {
	t.Helper()

	entMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	// inject some policies
	policyReq := structs.ACLPolicyBatchSetRequest{
		Policies: structs.ACLPolicies{
			&structs.ACLPolicy{
				ID:             testPolicyOperatorReadID,
				Name:           "operator-read",
				Rules:          `operator = "read"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
			&structs.ACLPolicy{
				ID:             testPolicyOperatorWriteID,
				Name:           "operator-write",
				Rules:          `operator = "write"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
			&structs.ACLPolicy{
				ID:             testPolicyACLReadID,
				Name:           "acl-read",
				Rules:          `acl = "read"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
			&structs.ACLPolicy{
				ID:             testPolicyACLDenyID,
				Name:           "acl-deny",
				Rules:          `acl = "deny"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
			&structs.ACLPolicy{
				ID:             testPolicyACLWriteID,
				Name:           "acl-write",
				Rules:          `acl = "write"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
			&structs.ACLPolicy{
				ID:             testPolicyNamespacedServiceReadID,
				Name:           "foo-service-ro",
				Rules:          `namespace "foo" { service_prefix "" { policy = "read" } }`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: entMeta,
			},
		},
	}

	respRaw, err := srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &policyReq)
	require.NoError(t, err)
	require.Nil(t, respRaw)

	// inject some roles

	roleReq := structs.ACLRoleBatchSetRequest{
		Roles: structs.ACLRoles{
			&structs.ACLRole{
				ID:   testRoleReadID,
				Name: "role1",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: testPolicyOperatorReadID,
					},
					{
						ID: testPolicyACLReadID,
					},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLRole{
				ID:   testRoleWriteID,
				Name: "role2",
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: testPolicyOperatorWriteID,
					},
					{
						ID: testPolicyACLWriteID,
					},
				},
				EnterpriseMeta: entMeta,
			},
		},
	}

	respRaw, err = srv.raftApplyMsgpack(structs.ACLRoleSetRequestType, &roleReq)
	require.NoError(t, err)
	require.Nil(t, respRaw)

	// inject some tokens

	tokenReq := structs.ACLTokenBatchSetRequest{
		Tokens: structs.ACLTokens{
			&structs.ACLToken{
				AccessorID:  "22500c91-723c-4335-be8a-6697417dc35b",
				SecretID:    testTokenOperatorReadSecret,
				Description: "operator read",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyOperatorReadID,
					},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLToken{
				AccessorID:  "de924f93-cfec-404c-9a7e-c1c9b96b8cae",
				SecretID:    testTokenOperatorWriteSecret,
				Description: "operator write",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: testPolicyOperatorWriteID},
					// acl:write is necessary to create a namespace with policy defaults
					{ID: testPolicyACLWriteID},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLToken{
				AccessorID:  "bd903c24-303b-46ea-9486-177bfe9a1b39",
				SecretID:    testTokenACLReadSecret,
				Description: "acl read",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyACLReadID,
					},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLToken{
				AccessorID:  "bd903c24-303b-46ea-9486-177bfe9a1b39",
				SecretID:    testTokenACLDenySecret,
				Description: "acl deny",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyACLDenyID,
					},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLToken{
				AccessorID:  "9d553898-d69b-4c5a-9c9b-e1dc091512fe",
				SecretID:    testTokenNSServiceReadSecret,
				Description: "foo-service-ro",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: testPolicyNamespacedServiceReadID,
					},
				},
				EnterpriseMeta: entMeta,
			},
			&structs.ACLToken{
				AccessorID:  "9d553898-d69b-4c5a-9c9b-e1dc09151233",
				SecretID:    testTokenNamespaceWriteSecret,
				Description: "operator write",
				Policies: []structs.ACLTokenPolicyLink{
					{ID: testPolicyOperatorWriteID},
				},
				EnterpriseMeta: entMeta,
			},
		},
	}

	respRaw, err = srv.raftApplyMsgpack(structs.ACLTokenSetRequestType, &tokenReq)
	require.NoError(t, err)
	require.Nil(t, respRaw)
}

func insertTestPartitionACLResources(t *testing.T, srv *Server) {
	t.Helper()

	// inject some policies
	policyReq := structs.ACLPolicyBatchSetRequest{
		Policies: structs.ACLPolicies{
			&structs.ACLPolicy{
				ID:             testPolicyWestID,
				Name:           testAmbiguousPolicy,
				Rules:          `acl = "write"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("west", acl.DefaultNamespaceName),
			},
			&structs.ACLPolicy{
				ID:             testPolicyEastID,
				Name:           testAmbiguousPolicy,
				Rules:          `acl = "write"`,
				Syntax:         acl.SyntaxCurrent,
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("east", acl.DefaultNamespaceName),
			},
		},
	}

	respRaw, err := srv.raftApplyMsgpack(structs.ACLPolicySetRequestType, &policyReq)
	require.NoError(t, err)
	require.Nil(t, respRaw)

	// inject some roles
	roleReq := structs.ACLRoleBatchSetRequest{
		Roles: structs.ACLRoles{
			&structs.ACLRole{
				ID:   testRoleWestID,
				Name: testAmbiguousRole,
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: testPolicyWestID,
					},
				},
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("west", acl.DefaultNamespaceName),
			},
			&structs.ACLRole{
				ID:   testRoleEastID,
				Name: testAmbiguousRole,
				Policies: []structs.ACLRolePolicyLink{
					{
						ID: testPolicyEastID,
					},
				},
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("east", acl.DefaultNamespaceName),
			},
		},
	}

	respRaw, err = srv.raftApplyMsgpack(structs.ACLRoleSetRequestType, &roleReq)
	require.NoError(t, err)
	require.Nil(t, respRaw)
}

func insertTestNamespaces(t *testing.T, srv *Server, partition string) {
	t.Helper()

	req := pbnamespace.NamespaceRaftWriteRequest{
		Namespaces: []*pbnamespace.Namespace{
			{
				Name:        "default",
				Partition:   partition,
				Description: "This is the default namespace",
			},
			{
				Name:        "foo",
				Partition:   partition,
				Description: "foo",
				Meta: map[string]string{
					"foo": "bar",
				},
			},
			{
				Name:        "bar",
				Partition:   partition,
				Description: "bar",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{
							ID: testPolicyOperatorReadID,
						},
					},
					RoleDefaults: []*pbacl.ACLLink{
						{
							ID: testRoleReadID,
						},
					},
				},
			},
		},
		AllowMissingACLIDs: true,
	}

	respRaw, err := srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
	require.NoError(t, err)
	require.Nil(t, respRaw)
}

// Create:
// - Two partitions: east, west
func insertTestPartitions(t *testing.T, srv *Server) {
	t.Helper()

	apReqs := []*pbpartition.PartitionWriteRequest{
		{
			Partition: &pbpartition.Partition{
				Name:        "east",
				Description: "east ap",
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		},
		{
			Partition: &pbpartition.Partition{
				Name:        "west",
				Description: "west ap",
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		},
	}

	for _, req := range apReqs {
		respRaw, err := srv.raftApplyProtobuf(structs.PartitionWriteRequestType, req)
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}
}

// Create:
// - Namespace "foo" in each partition that links to ambiguously named roles and policies
func insertTestPartitionedNamespaces(t *testing.T, codec rpc.ClientCodec) {
	t.Helper()

	nsReqs := []*pbnamespace.NamespaceWriteRequest{
		{
			Namespace: &pbnamespace.Namespace{
				Name:        "foo",
				Description: "east foo",
				Partition:   "east",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{
							Name: testAmbiguousPolicy,
						},
					},
					RoleDefaults: []*pbacl.ACLLink{
						{
							Name: testAmbiguousRole,
						},
					},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		},
		{
			Namespace: &pbnamespace.Namespace{
				Name:        "foo",
				Description: "west foo",
				Partition:   "west",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{
							Name: testAmbiguousPolicy,
						},
					},
					RoleDefaults: []*pbacl.ACLLink{
						{
							Name: testAmbiguousRole,
						},
					},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		},
	}

	for _, req := range nsReqs {
		var out pbnamespace.Namespace
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &req, &out)
		require.NoError(t, err)
	}
}

func TestNamespaceRPC_Read(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// This test will use a shared server for all of the subtests
	// It is important that the subtests are not parallelized
	// in order for this function to remain for the lifetime of all
	// subtests.

	// Going to enable ACLs here as some tests will require them.
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// inject common ACL stuff
	insertTestNamespaceACLResources(t, s1)

	// inject some namespaces that we can read back
	insertTestNamespaces(t, s1, "default")

	// Insert a token in part=part1, ns=bar
	var tokenSecretPart1Bar string
	{
		partitionClient := testPartitionClient(t, s1)
		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition:        &pbpartition.Partition{Name: "part1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		})
		require.NoError(t, err)

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "bar", func(ns *pbnamespace.Namespace) {
			ns.Partition = "part1"
		}))

		tokenSecretPart1Bar = createPartitionedToken(t, s1, "part1", "bar", `service "web" { policy = "write" }`)
	}

	t.Run("NonBlocking", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		// ensure that the lookup is case insensitive
		args := pbnamespace.NamespaceReadRequest{
			Name:             "FoO",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenOperatorReadSecret},
		}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out))

		require.Equal(t, "default", out.Namespace.Partition)
		require.Equal(t, "foo", out.Namespace.Name)
		require.Equal(t, "foo", out.Namespace.Description)
		require.Contains(t, out.Namespace.Meta, "foo")
		require.Nil(t, out.Namespace.ACLs)
	})

	t.Run("ACL Denied", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "foo",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenACLReadSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("Allow Token Namespace", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "default",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenACLDenySecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.NoError(t, err)
		require.Equal(t, "default", out.Namespace.Name)
		require.Equal(t, "default", out.Namespace.Partition)
	})

	t.Run("Allow Token Namespace in Partition", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "bar",
			Partition:        "part1",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: tokenSecretPart1Bar},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.NoError(t, err)
		require.Equal(t, "bar", out.Namespace.Name)
		require.Equal(t, "part1", out.Namespace.Partition)
	})

	t.Run("Allow Token Namespace in Partition and infer Partition from Token", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "bar",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: tokenSecretPart1Bar},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.NoError(t, err)
		require.Equal(t, "bar", out.Namespace.Name)
		require.Equal(t, "part1", out.Namespace.Partition)
	})

	t.Run("Disallow Anonymous Token", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "default",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("ACL Not Found", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             "foo",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: "aa7b1635-a151-4a25-ba3d-1ba75bbdd881"},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "ACL not found")
	})

	t.Run("Blocking", func(t *testing.T) {
		type partitionCase struct {
			name string
		}
		for _, tc := range []struct {
			partition      string
			readNamespace  string
			writeNamespace string
		}{
			{
				partition:      "default",
				readNamespace:  "foo",
				writeNamespace: "baz",
			},
			{
				partition:      "part1",
				readNamespace:  "bar",
				writeNamespace: "baz",
			},
		} {
			t.Run("in partition "+tc.partition, func(t *testing.T) {
				_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo"})
				require.NoError(t, err)
				require.NotNil(t, ns)

				out := &pbnamespace.NamespaceResponse{}
				args := pbnamespace.NamespaceReadRequest{
					Name:             tc.readNamespace,
					Partition:        tc.partition,
					TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
					QueryOptions: &pbcommon.QueryOptions{
						Token:         testTokenOperatorReadSecret,
						MinQueryIndex: ns.ModifyIndex,
						MaxQueryTime:  durationpb.New(time.Second),
					},
				}

				// write some other data, if our blocking is correct the future Namespace.Read shouldn't return
				// until the update to the "foo" namespace is done. If the blocking is incorrect it will return
				// immediately with incorrect results.
				_, err = s1.raftApplyProtobuf(structs.NamespaceWriteRequestType, &pbnamespace.NamespaceRaftWriteRequest{
					Namespaces: []*pbnamespace.Namespace{
						{
							Name:      tc.writeNamespace,
							Partition: tc.partition,
						},
					},
				})
				require.NoError(t, err)

				time.AfterFunc(250*time.Millisecond, func() {
					s1.raftApplyProtobuf(structs.NamespaceWriteRequestType, &pbnamespace.NamespaceRaftWriteRequest{
						Namespaces: []*pbnamespace.Namespace{
							{
								Name:        tc.readNamespace,
								Partition:   tc.partition,
								Description: "Updated",
							},
						},
					})
				})
				require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, out))
				require.NotNil(t, out)
				require.Equal(t, "Updated", out.Namespace.Description, "Namespace.Read became unblocked too early")
			})
		}
	})
}

// This test verifies that namespaces get linked to the correct policy and role
// IDs when linked by name. To verify it we create two distinct partitions and
// inside of each we create ambiguously named namespaces, roles, and policies.
func TestNamespaceRPC_Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Creating:
	// - Two partitions: east, west
	insertTestPartitions(t, s1)

	insertTestPartitionACLResources(t, s1)

	// Create ambiguously named namespaces in different partitions to ensure their ACL links and
	// deletions are processed separately.
	//
	// - Namespace "foo" in each partition that links to ambiguously named roles and policies
	insertTestPartitionedNamespaces(t, codec)

	t.Run("Valid ACL Links", func(t *testing.T) {
		metas := []acl.EnterpriseMeta{
			acl.NewEnterpriseMetaWithPartition("west", "foo"),
			acl.NewEnterpriseMetaWithPartition("east", "foo"),
		}

		// Each role and policy has a distinct ID but overlapping name.
		// The maps below associate the unique IDs with the right partition.
		assert.NotEqual(t, testRoleWestID, testRoleEastID)
		roleMap := map[string]string{
			"west": testRoleWestID,
			"east": testRoleEastID,
		}

		assert.NotEqual(t, testPolicyWestID, testPolicyEastID)
		policyMap := map[string]string{
			"west": testPolicyWestID,
			"east": testPolicyEastID,
		}

		for _, meta := range metas {
			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: meta.Namespace, EnterpriseMeta: meta})
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.NotNil(t, ns.ACLs)

			expectPolicies := []*pbacl.ACLLink{
				{
					Name: testAmbiguousPolicy,
					ID:   policyMap[meta.Partition],
				},
			}
			prototest.AssertDeepEqual(t, expectPolicies, ns.ACLs.PolicyDefaults)

			expectRoles := []*pbacl.ACLLink{
				{
					Name: testAmbiguousRole,
					ID:   roleMap[meta.Partition],
				},
			}
			prototest.AssertDeepEqual(t, expectRoles, ns.ACLs.RoleDefaults)
		}
	})

	t.Run("Invalid ACL Links - Policy references other non-default namespace", func(t *testing.T) {
		policyReq := structs.ACLPolicyBatchSetRequest{
			Policies: structs.ACLPolicies{
				&structs.ACLPolicy{
					ID:             testPolicyACLWriteID,
					Name:           "test-policy",
					Rules:          `acl = "write"`,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "west", Namespace: "foo"},
				},
			},
		}
		respRaw, err := s1.raftApplyMsgpack(structs.ACLPolicySetRequestType, &policyReq)
		require.NoError(t, err)
		require.Nil(t, respRaw)

		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				// Does not match "foo"
				Name: "my-ns",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{{ID: testPolicyACLWriteID}},
				},
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err = msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		expectErr := fmt.Sprintf(
			`Namespace "default/my-ns" cannot reference ACL Policy ID %q in distinct partition/namespace: "west/foo"`,
			testPolicyACLWriteID,
		)
		require.Error(t, err, expectErr)
	})

	t.Run("Invalid ACL Links - Policy references other non-default namespace", func(t *testing.T) {
		roleID := "a71f840a-00ab-4fe5-90ba-120a1d8e51d2"

		roleReq := structs.ACLRoleBatchSetRequest{
			Roles: structs.ACLRoles{
				&structs.ACLRole{
					Name: "test-role",
					ID:   roleID,
					Policies: []structs.ACLRolePolicyLink{
						{
							ID: testPolicyACLWriteID,
						},
					},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "west", Namespace: "foo"},
				},
			},
		}
		respRaw, err := s1.raftApplyMsgpack(structs.ACLRoleSetRequestType, &roleReq)
		require.NoError(t, err)
		require.Nil(t, respRaw)

		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				// Does not match "foo"
				Name: "my-ns",
				ACLs: &pbnamespace.NamespaceACLConfig{
					RoleDefaults: []*pbacl.ACLLink{{ID: roleID}},
				},
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err = msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		expectErr := fmt.Sprintf(
			`Namespace "default/my-ns" cannot reference ACL Role ID %q in distinct partition/namespace: "west/foo"`,
			testPolicyACLWriteID,
		)
		require.Error(t, err, expectErr)
	})

	t.Run("Invalid ACL Links - Policy references other partition", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:      "foo",
				Partition: "default",
				ACLs: &pbnamespace.NamespaceACLConfig{
					// ID exists in partition "west"
					PolicyDefaults: []*pbacl.ACLLink{{ID: testPolicyWestID}},
				},
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		expectErr := fmt.Sprintf(
			`Namespace "default/foo" cannot reference ACL Policy ID %q in distinct partition/namespace: "west/foo"`,
			testPolicyACLWriteID,
		)
		require.Error(t, err, expectErr)
	})

	t.Run("Invalid ACL Links - Role references other partition", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:      "foo",
				Partition: "default",
				ACLs: &pbnamespace.NamespaceACLConfig{
					// ID exists in partition "west"
					RoleDefaults: []*pbacl.ACLLink{{ID: testRoleWestID}},
				},
			},
			WriteRequest: &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		expectErr := fmt.Sprintf(
			`Namespace "default/foo" cannot reference ACL Role ID %q in distinct partition/namespace: "west/foo"`,
			testPolicyACLWriteID,
		)
		require.Error(t, err, expectErr)
	})

	t.Run("Delete", func(t *testing.T) {
		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo",
			Partition:        "west",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)
		require.NoError(t, err)

		// Namespace in west partition should be gone
		westMeta := acl.NewEnterpriseMetaWithPartition("west", "foo")
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo", EnterpriseMeta: westMeta})
		require.NoError(t, err)
		require.True(t, ns == nil || !ns.IsActive())

		// Namespace in east partition should remain
		eastMeta := acl.NewEnterpriseMetaWithPartition("east", "foo")
		_, ns, err = s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo", EnterpriseMeta: eastMeta})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "east", ns.Partition)
	})
}

func TestNamespaceRPC_CRUD_Namespace_Authz(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// This test will use a shared server for all of the subtests
	// It is important that the subtests are not parallelized
	// in order for this function to remain for the lifetime of all
	// subtests.

	// Going to enable ACLs here as some tests will require them.
	_, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	testutil.RunStep(t, "create partitions with stuff", func(t *testing.T) {
		partitionClient := testPartitionClient(t, s1)
		for _, name := range []string{"part1", "part2"} {
			_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
				Partition:        &pbpartition.Partition{Name: name},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			})
			require.NoError(t, err)
		}
	})

	var lastID int
	nextSuffix := func() string {
		lastID++
		return strconv.Itoa(lastID)
	}

	type testcase struct {
		name           string
		tokenPartition string
		rules          string

		canReadDefaultFoo bool
		canReadDefaultBar bool
		canReadPart1Foo   bool
		canReadPart1Bar   bool
		canReadPart2Foo   bool
		canReadPart2Bar   bool

		canWriteDefaultFoo bool
		canWriteDefaultBar bool
		canWritePart1Foo   bool
		canWritePart1Bar   bool
		canWritePart2Foo   bool
		canWritePart2Bar   bool
	}
	cases := []testcase{
		// ===== can read all of the things =====
		{
			name:              "token in default with partition:ALL:namespace:ALL:read",
			rules:             `partition_prefix "" { namespace_prefix "" { policy = "read" } }`,
			canReadDefaultFoo: true,
			canReadDefaultBar: true,
			canReadPart1Foo:   true,
			canReadPart1Bar:   true,
			canReadPart2Foo:   true,
			canReadPart2Bar:   true,
		},
		// ===== can write all of the things =====
		{
			name:               "token in default with partition:ALL:namespace:ALL:write",
			rules:              `partition_prefix "" { namespace_prefix "" { policy = "write" } }`,
			canReadDefaultFoo:  true,
			canReadDefaultBar:  true,
			canReadPart1Foo:    true,
			canReadPart1Bar:    true,
			canReadPart2Foo:    true,
			canReadPart2Bar:    true,
			canWriteDefaultFoo: true,
			canWriteDefaultBar: true,
			canWritePart1Foo:   true,
			canWritePart1Bar:   true,
			canWritePart2Foo:   true,
			canWritePart2Bar:   true,
		},
		// ===== tokens in part1 : read =====
		{
			name:              "token in part1 with namespace:ALL:read",
			tokenPartition:    "part1",
			rules:             `namespace_prefix "" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   true,
			canReadPart1Bar:   true,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		{
			name:              "token in part1 with namespace:bar:read",
			tokenPartition:    "part1",
			rules:             `namespace_prefix "bar" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   true,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		{
			name:              "token in part1 with namespace:foo:read",
			tokenPartition:    "part1",
			rules:             `namespace_prefix "foo" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   true,
			canReadPart1Bar:   false,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		// ===== tokens in part1 : write =====
		{
			name:               "token in part1 with namespace:ALL:write",
			tokenPartition:     "part1",
			rules:              `namespace_prefix "" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    true,
			canReadPart1Bar:    true,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   true,
			canWritePart1Bar:   true,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		{
			name:               "token in part1 with namespace:bar:write",
			tokenPartition:     "part1",
			rules:              `namespace_prefix "bar" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    true,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   true,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		{
			name:               "token in part1 with namespace:foo:write",
			tokenPartition:     "part1",
			rules:              `namespace_prefix "foo" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    true,
			canReadPart1Bar:    false,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   true,
			canWritePart1Bar:   false,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		// ===== tokens in part2 : read =====
		{
			name:              "token in part2 with namespace:ALL:read",
			tokenPartition:    "part2",
			rules:             `namespace_prefix "" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   true,
			canReadPart2Bar:   true,
		},
		{
			name:              "token in part2 with namespace:bar:read",
			tokenPartition:    "part2",
			rules:             `namespace_prefix "bar" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   false,
			canReadPart2Bar:   true,
		},
		{
			name:              "token in part2 with namespace:foo:read",
			tokenPartition:    "part2",
			rules:             `namespace_prefix "foo" { policy = "read" }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   true,
			canReadPart2Bar:   false,
		},
		// ===== tokens in part2 : write =====
		{
			name:               "token in part2 with namespace:ALL:write",
			tokenPartition:     "part2",
			rules:              `namespace_prefix "" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    true,
			canReadPart2Bar:    true,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   true,
			canWritePart2Bar:   true,
		},
		{
			name:               "token in part2 with namespace:bar:write",
			tokenPartition:     "part2",
			rules:              `namespace_prefix "bar" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    false,
			canReadPart2Bar:    true,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   false,
			canWritePart2Bar:   true,
		},
		{
			name:               "token in part2 with namespace:foo:write",
			tokenPartition:     "part2",
			rules:              `namespace_prefix "foo" { policy = "write" }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    true,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   true,
			canWritePart2Bar:   false,
		},
		// ===== tokens in default with part1 permissions : read =====
		{
			name:              "token in default with partition:part1:namespace:ALL:read",
			rules:             `partition "part1" { namespace_prefix "" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   true,
			canReadPart1Bar:   true,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		{
			name:              "token in default with partition:part1:namespace:bar:read",
			rules:             `partition "part1" { namespace_prefix "bar" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   true,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		{
			name:              "token in default with partition:part1:namespace:foo:read",
			rules:             `partition "part1" { namespace_prefix "foo" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   true,
			canReadPart1Bar:   false,
			canReadPart2Foo:   false,
			canReadPart2Bar:   false,
		},
		// ===== tokens in default with part1 permissions : write =====
		{
			name:               "token in default with partition:part1:namespace:ALL:write",
			rules:              `partition "part1" { namespace_prefix "" { policy = "write" } }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    true,
			canReadPart1Bar:    true,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   true,
			canWritePart1Bar:   true,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		{
			name:               "token in default with partition:part1:namespace:bar:write",
			rules:              `partition "part1" { namespace_prefix "bar" { policy = "write" } }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    true,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   true,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		{
			name:               "token in default with partition:part1:namespace:foo:write",
			rules:              `partition "part1" { namespace_prefix "foo" { policy = "write" } }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    true,
			canReadPart1Bar:    false,
			canReadPart2Foo:    false,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   true,
			canWritePart1Bar:   false,
			canWritePart2Foo:   false,
			canWritePart2Bar:   false,
		},
		// ===== tokens in default with part2 permissions : read =====
		{
			name:              "token in default with partition:part2:namespace:ALL:read",
			rules:             `partition "part2" { namespace_prefix "" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   true,
			canReadPart2Bar:   true,
		},
		{
			name:              "token in default with partition:part2:namespace:bar:read",
			rules:             `partition "part2" { namespace_prefix "bar" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   false,
			canReadPart2Bar:   true,
		},
		{
			name:              "token in default with partition:part2:namespace:foo:read",
			rules:             `partition "part2" { namespace_prefix "foo" { policy = "read" } }`,
			canReadDefaultFoo: false,
			canReadDefaultBar: false,
			canReadPart1Foo:   false,
			canReadPart1Bar:   false,
			canReadPart2Foo:   true,
			canReadPart2Bar:   false,
		},
		// ===== tokens in default with part2 permissions : write =====
		{
			name:               "token in default with partition:part2:namespace:ALL:write",
			rules:              `partition "part2" { namespace_prefix "" { policy = "write" } }`,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   true,
			canWritePart2Bar:   true,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    true,
			canReadPart2Bar:    true,
		},
		{
			name:               "token in default with partition:part2:namespace:bar:write",
			rules:              `partition "part2" { namespace_prefix "bar" { policy = "write" } }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    false,
			canReadPart2Bar:    true,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   false,
			canWritePart2Bar:   true,
		},
		{
			name:               "token in default with partition:part2:namespace:foo:write",
			rules:              `partition "part2" { namespace_prefix "foo" { policy = "write" } }`,
			canReadDefaultFoo:  false,
			canReadDefaultBar:  false,
			canReadPart1Foo:    false,
			canReadPart1Bar:    false,
			canReadPart2Foo:    true,
			canReadPart2Bar:    false,
			canWriteDefaultFoo: false,
			canWriteDefaultBar: false,
			canWritePart1Foo:   false,
			canWritePart1Bar:   false,
			canWritePart2Foo:   true,
			canWritePart2Bar:   false,
		},
	}
	tryNamespaceRead := func(partition, namespace, token string) error {
		{
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name:      namespace,
					Partition: partition,
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			if err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out); err != nil {
				return fmt.Errorf("cannot create data to read: %w", err)
			}
		}
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceReadRequest{
			Name:             namespace,
			Partition:        partition,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: token},
		}
		return msgpackrpc.CallWithCodec(codec, "Namespace.Read", &args, &out)
	}
	tryNamespaceList := func(partition, namespace, token string) error {
		{
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name:      namespace,
					Partition: partition,
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			if err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out); err != nil {
				return fmt.Errorf("cannot create data to list: %w", err)
			}
		}
		var out pbnamespace.NamespacesResponse
		args := pbnamespace.NamespaceListRequest{
			Partition:        partition,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: token},
		}
		if err := msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out); err != nil {
			return err
		}

		for _, ns := range out.Namespaces {
			if ns.Name == namespace {
				return nil
			}
		}
		return acl.ErrPermissionDenied // fake it
	}
	tryNamespaceWrite := func(partition, namespace, token string) error {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        namespace,
				Partition:   partition,
				Description: partition + "/" + namespace,
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: token},
		}
		return msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
	}
	tryNamespaceDelete := func(partition, namespace, token string) error {
		{
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name:      namespace,
					Partition: partition,
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			if err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out); err != nil {
				return fmt.Errorf("cannot create data to delete: %w", err)
			}
		}
		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             namespace,
			Partition:        partition,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: token},
		}
		return msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)
	}
	expectResult := func(t *testing.T, err error, expectOK bool) {
		t.Helper()
		if expectOK {
			require.NoError(t, err)
		} else {
			testutil.RequireErrorContains(t, err, "Permission denied")
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokenSecret := createPartitionedToken(t, s1, tc.tokenPartition, "default", tc.rules)

			t.Run("read", func(t *testing.T) {
				expectResult(t, tryNamespaceRead("default", "foo", tokenSecret), tc.canReadDefaultFoo)
				expectResult(t, tryNamespaceRead("default", "bar", tokenSecret), tc.canReadDefaultBar)

				expectResult(t, tryNamespaceRead("part1", "foo", tokenSecret), tc.canReadPart1Foo)
				expectResult(t, tryNamespaceRead("part1", "bar", tokenSecret), tc.canReadPart1Bar)

				expectResult(t, tryNamespaceRead("part2", "foo", tokenSecret), tc.canReadPart2Foo)
				expectResult(t, tryNamespaceRead("part2", "bar", tokenSecret), tc.canReadPart2Bar)
			})

			t.Run("write", func(t *testing.T) {
				expectResult(t, tryNamespaceWrite("default", "foo"+nextSuffix(), tokenSecret), tc.canWriteDefaultFoo)
				expectResult(t, tryNamespaceWrite("default", "bar"+nextSuffix(), tokenSecret), tc.canWriteDefaultBar)

				expectResult(t, tryNamespaceWrite("part1", "foo"+nextSuffix(), tokenSecret), tc.canWritePart1Foo)
				expectResult(t, tryNamespaceWrite("part1", "bar"+nextSuffix(), tokenSecret), tc.canWritePart1Bar)

				expectResult(t, tryNamespaceWrite("part2", "foo"+nextSuffix(), tokenSecret), tc.canWritePart2Foo)
				expectResult(t, tryNamespaceWrite("part2", "bar"+nextSuffix(), tokenSecret), tc.canWritePart2Bar)
			})

			t.Run("list", func(t *testing.T) {
				expectResult(t, tryNamespaceList("default", "foo", tokenSecret), tc.canReadDefaultFoo)
				expectResult(t, tryNamespaceList("default", "bar", tokenSecret), tc.canReadDefaultBar)

				expectResult(t, tryNamespaceList("part1", "foo", tokenSecret), tc.canReadPart1Foo)
				expectResult(t, tryNamespaceList("part1", "bar", tokenSecret), tc.canReadPart1Bar)

				expectResult(t, tryNamespaceList("part2", "foo", tokenSecret), tc.canReadPart2Foo)
				expectResult(t, tryNamespaceList("part2", "bar", tokenSecret), tc.canReadPart2Bar)
			})

			t.Run("delete", func(t *testing.T) {
				expectResult(t, tryNamespaceDelete("default", "foo"+nextSuffix(), tokenSecret), tc.canWriteDefaultFoo)
				expectResult(t, tryNamespaceDelete("default", "bar"+nextSuffix(), tokenSecret), tc.canWriteDefaultBar)

				expectResult(t, tryNamespaceDelete("part1", "foo"+nextSuffix(), tokenSecret), tc.canWritePart1Foo)
				expectResult(t, tryNamespaceDelete("part1", "bar"+nextSuffix(), tokenSecret), tc.canWritePart1Bar)

				expectResult(t, tryNamespaceDelete("part2", "foo"+nextSuffix(), tokenSecret), tc.canWritePart2Foo)
				expectResult(t, tryNamespaceDelete("part2", "bar"+nextSuffix(), tokenSecret), tc.canWritePart2Bar)
			})
		})
	}
}

func TestNamespaceRPC_Write(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// This test will use a shared server for all of the subtests
	// It is important that the subtests are not parallelized
	// in order for this function to remain for the lifetime of all
	// subtests.

	// Going to enable ACLs here as some tests will require them.
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Stop the background routines to finalize partition and namespace deletes
	// so we have some marked-as-deleted-but-not-yet-deleted stuff linger for a
	// long time during the test.
	<-s1.leaderRoutineManager.Stop(namespaceDeletionRoutineName)
	<-s1.leaderRoutineManager.Stop(partitionDeletionRoutineName)

	// inject common ACL stuff
	insertTestNamespaceACLResources(t, s1)

	createPartitionedPolicy := func(t *testing.T, partition, namespace, name, rules string) string {
		p, err := upsertTestCustomizedPolicy(codec, testNamespaceRootToken, "dc1", func(policy *structs.ACLPolicy) {
			policy.Name = name
			policy.Rules = rules
			policy.EnterpriseMeta = acl.EnterpriseMeta{
				Partition: partition,
				Namespace: namespace,
			}
		})
		require.NoError(t, err)
		return p.ID
	}

	createPartitionedRole := func(t *testing.T, partition, namespace, name string, policyIDs []string) string {
		r, err := upsertTestCustomizedRole(codec, testNamespaceRootToken, "dc1", func(role *structs.ACLRole) {
			role.Name = name
			for _, id := range policyIDs {
				role.Policies = append(role.Policies, structs.ACLRolePolicyLink{
					ID: id,
				})
				role.EnterpriseMeta = acl.EnterpriseMeta{
					Partition: partition,
					Namespace: namespace,
				}
			}
		})
		require.NoError(t, err)
		return r.ID
	}

	testutil.RunStep(t, "create partitions with stuff", func(t *testing.T) {
		partitionClient := testPartitionClient(t, s1)
		for _, name := range []string{"part1", "part2"} {
			_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
				Partition:        &pbpartition.Partition{Name: name},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			})
			require.NoError(t, err)
		}

		createPartitionedPolicy(t, "part1", "default", "kv-read-all", `
			namespace_prefix "" {
				key_prefix "" {
					policy = "read"
				}
			} `)

		policyIDPart1ReadNode := createPartitionedPolicy(t, "part1", "default", "node-read-some", `
			namespace "zzz" {
				node_read "" {
					policy = "read"
				}
			} `)

		createPartitionedRole(t, "part1", "default", "node-read-some", []string{policyIDPart1ReadNode})
	})

	testutil.RunStep(t, "create and mark a partition as deleted", func(t *testing.T) {
		partitionClient := testPartitionClient(t, s1)

		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name: "deleted",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		})
		require.NoError(t, err)

		_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name:             "deleted",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		})
		require.NoError(t, err)
	})

	var lastID int
	nextSuffix := func() string {
		lastID++
		return strconv.Itoa(lastID)
	}

	t.Run("ACL Denied", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "foo",
				Description: "foo",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorReadSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("ACL Not Found", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "foo",
				Description: "foo",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: "356eb15e-9dfb-4e26-a731-df4e80da03c2"},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "ACL not found")
	})

	t.Run("Reserved Namespaces", func(t *testing.T) {
		for _, reservedName := range []string{"system", "universal", "operator", "root"} {
			t.Run(reservedName, func(t *testing.T) {
				var out pbnamespace.Namespace
				args := pbnamespace.NamespaceWriteRequest{
					Namespace: &pbnamespace.Namespace{
						Name: reservedName,
					},
					TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
					WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
				}
				err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

				require.Error(t, err)
				require.Contains(t, err.Error(), "reserved for future internal use")
			})
		}
	})

	t.Run("Invalid Namespace Name", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name: "_foo_",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "is not a valid DNS hostname")
	})

	t.Run("consul Namespace", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name: "consul",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.NoError(t, err)
		require.Equal(t, "default", out.Partition)
		require.Equal(t, "consul", out.Name)

		// now delete it
		var deleteOut struct{}
		deleteArgs := pbnamespace.NamespaceDeleteRequest{
			Name:             "consul",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &deleteArgs, &deleteOut))
	})

	t.Run("Invalid Namespace Name With Spaces", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name: "no spaces allowed",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "is not a valid DNS hostname")
	})

	t.Run("Create", func(t *testing.T) {
		suffix := nextSuffix()

		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Description: "created",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{{Name: "operator-read"}},
					RoleDefaults:   []*pbacl.ACLLink{{Name: "role1"}},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.NoError(t, err)
		// ensure this gets normalized to lowercase
		require.Equal(t, "created"+suffix, out.Name)
		require.Equal(t, "default", out.Partition)
		require.NotEqual(t, uint64(0), out.CreateIndex)
		require.NotEqual(t, uint64(0), out.ModifyIndex)
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "created" + suffix})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 1)
		require.Len(t, ns.ACLs.RoleDefaults, 1)
		// not bothering checking that the links as those are managed in the FSM and tested elsewhere
		require.Nil(t, ns.DeletedAt)

		_, policy, err := s1.fsm.State().ACLPolicyGetByName(nil, "namespace-management", &acl.EnterpriseMeta{
			Namespace: "created" + suffix,
		})
		require.NoError(t, err)
		require.NotNil(t, policy)
		require.Equal(t, "default", policy.Partition)
		require.Equal(t, "created"+suffix, policy.Namespace)
		require.Equal(t, structs.ACLPolicyNamespaceManagement, policy.Rules)
	})

	t.Run("Create with cross-namespace same-partition default policy is allowed", func(t *testing.T) {
		for _, partition := range []string{pbpartition.DefaultName, "part1"} {
			t.Run("in the "+partition+" partition", func(t *testing.T) {
				// create two namespaces
				require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "cross-assign-ns-1", func(ns *pbnamespace.Namespace) {
					ns.Partition = partition
				}))
				require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "cross-assign-ns-2", func(ns *pbnamespace.Namespace) {
					ns.Partition = partition
				}))

				ns1PolicyID := createPartitionedPolicy(t, partition, "cross-assign-ns-1", "kv-read-all", `
					key_prefix "" {
						policy = "read"
					} `)
				ns2PolicyID := createPartitionedPolicy(t, partition, "cross-assign-ns-2", "kv-read-all", `
					key_prefix "" {
						policy = "read"
					} `)

				t.Logf("ns1 Policy ID: %s", ns1PolicyID)
				t.Logf("ns2 Policy ID: %s", ns2PolicyID)

				suffix := nextSuffix()

				var out pbnamespace.Namespace
				args := pbnamespace.NamespaceWriteRequest{
					Namespace: &pbnamespace.Namespace{
						Name:        "CrEaTeD" + suffix,
						Description: "created",
						Partition:   partition,
						ACLs: &pbnamespace.NamespaceACLConfig{
							PolicyDefaults: []*pbacl.ACLLink{
								{ID: ns1PolicyID},
								{ID: ns2PolicyID},
							},
						},
					},
					TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
					// Use the root token so we're not testing ACLs in this test.
					WriteRequest: &pbcommon.WriteRequest{Token: testNamespaceRootToken},
				}
				err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
				require.NoError(t, err)

				// ensure this gets normalized to lowercase
				require.Equal(t, "created"+suffix, out.Name)
				require.Equal(t, partition, out.Partition)
				require.NotEqual(t, uint64(0), out.CreateIndex)
				require.NotEqual(t, uint64(0), out.ModifyIndex)
				require.NotNil(t, out.ACLs)
				require.Len(t, out.ACLs.PolicyDefaults, 2)
				require.Len(t, out.ACLs.RoleDefaults, 0)

				_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
					Value:          "created" + suffix,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: partition},
				})
				require.NoError(t, err)
				require.NotNil(t, ns)
				require.NotNil(t, ns.ACLs)
				require.Len(t, ns.ACLs.PolicyDefaults, 2)
				require.Len(t, ns.ACLs.RoleDefaults, 0)
				// not bothering checking that the links as those are managed in the FSM and tested elsewhere
				require.Nil(t, ns.DeletedAt)
			})
		}
	})

	t.Run("Create with cross-partition default policy is not allowed", func(t *testing.T) {
		part1PolicyID := createPartitionedPolicy(t, "part1", "default", "kv-read-all-cross-partition", `
					key_prefix "" {
						policy = "read"
					} `)

		suffix := nextSuffix()

		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Description: "created",
				Partition:   "part2",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{ID: part1PolicyID},
					},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			// Use the root token so we're not testing ACLs in this test.
			WriteRequest: &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		testutil.RequireErrorContains(t, err, `cannot reference ACL Policy ID "`+part1PolicyID+`" in distinct partition/namespace`)
	})

	t.Run("ACL ns read acl none", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "read"
			}`)

		suffix := nextSuffix()

		args := &pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Partition:   "part1",
				Description: "created",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		args2 := proto.Clone(args).(*pbnamespace.NamespaceWriteRequest)
		args2.Namespace.ACLs = &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{{Name: "kv-read-all"}},
			RoleDefaults:   []*pbacl.ACLLink{{Name: "node-read-some"}},
		}

		t.Run("Create in partition ACL denied", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})

		t.Run("Create in partition ACL denied with ACLs block", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args2, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})
	})

	t.Run("ACL ns read acl write", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "read"
				acl = "write"
			}`)

		suffix := nextSuffix()

		args := &pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Partition:   "part1",
				Description: "created",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		args2 := proto.Clone(args).(*pbnamespace.NamespaceWriteRequest)
		args2.Namespace.ACLs = &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{{Name: "kv-read-all"}},
			RoleDefaults:   []*pbacl.ACLLink{{Name: "node-read-some"}},
		}

		t.Run("Create in partition ACL denied", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})

		t.Run("Create in partition ACL denied with ACLs block", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args2, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})
	})

	t.Run("ACL ns write acl none", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "write"
			}`)

		suffix := nextSuffix()

		args := &pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Partition:   "part1",
				Description: "created",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		t.Run("Create in partition ACL allowed", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", args, &out)
			require.NoError(t, err)
			// NOTE: only doing the extensive verification on the full-acl-grant testcase below
		})

		t.Run("Create in partition ACL denied with ACLs block", func(t *testing.T) {
			args2 := proto.Clone(args).(*pbnamespace.NamespaceWriteRequest)
			args2.Namespace.ACLs = &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{{Name: "kv-read-all"}},
				RoleDefaults:   []*pbacl.ACLLink{{Name: "node-read-some"}},
			}

			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", args2, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})
	})

	t.Run("ACL ns write acl read", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "write"
				acl = "read"
			}`)

		suffix := nextSuffix()

		args := &pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Partition:   "part1",
				Description: "created",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}

		t.Run("Create in partition ACL allowed", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			require.NoError(t, err)
			// NOTE: only doing the extensive verification on the full-acl-grant testcase below
		})

		t.Run("Create in partition ACL denied with ACLs block", func(t *testing.T) {
			args2 := proto.Clone(args).(*pbnamespace.NamespaceWriteRequest)
			args2.Namespace.ACLs = &pbnamespace.NamespaceACLConfig{
				PolicyDefaults: []*pbacl.ACLLink{{Name: "kv-read-all"}},
				RoleDefaults:   []*pbacl.ACLLink{{Name: "node-read-some"}},
			}
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", args2, &out)
			require.Error(t, err)
			require.Contains(t, err.Error(), "Permission denied")
		})
	})

	t.Run("ACL ns write acl write", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "write"
				acl = "write"
			}`)

		suffix1 := nextSuffix()
		ns := &pbnamespace.Namespace{
			Name:        "CrEaTeD" + suffix1,
			Partition:   "part1",
			Description: "created",
		}
		dc := pbcommon.TargetDatacenter{Datacenter: "dc1"}
		writeRequest := pbcommon.WriteRequest{Token: tokenSecret}
		args := &pbnamespace.NamespaceWriteRequest{
			Namespace:        ns,
			TargetDatacenter: &dc,
			WriteRequest:     &writeRequest,
		}

		suffix2 := nextSuffix()
		args2 := proto.Clone(args).(*pbnamespace.NamespaceWriteRequest)
		ns2 := proto.Clone(ns).(*pbnamespace.Namespace)
		ns2.Name = "CrEaTeD" + suffix2
		ns2.ACLs = &pbnamespace.NamespaceACLConfig{
			PolicyDefaults: []*pbacl.ACLLink{{Name: "kv-read-all"}},
			RoleDefaults:   []*pbacl.ACLLink{{Name: "node-read-some"}},
		}
		args2.Namespace = ns2

		suffix3 := nextSuffix()
		args3 := args
		ns3 := proto.Clone(ns).(*pbnamespace.Namespace)
		ns3.Name = "CrEaTeD" + suffix3
		ns3.Partition = ""
		args3.Namespace = ns3

		t.Run("Create in partition ACL allowed", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			require.NoError(t, err)
			// NOTE: only doing the extensive verification on the full-acl-grant testcase below
		})

		t.Run("Create in partition ACL allowed with ACLs block", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args2, &out)
			require.NoError(t, err)

			// NOTE: only doing the extensive verification on the full-acl-grant testcase here

			// ensure this gets normalized to lowercase
			require.Equal(t, "created"+suffix2, out.Name)
			require.Equal(t, "part1", out.Partition)
			require.NotEqual(t, uint64(0), out.CreateIndex)
			require.NotEqual(t, uint64(0), out.ModifyIndex)

			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
				Value:          "created" + suffix2,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
			})
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.NotNil(t, ns.ACLs)
			require.Equal(t, "part1", ns.Partition)
			require.Len(t, ns.ACLs.PolicyDefaults, 1)
			require.Len(t, ns.ACLs.RoleDefaults, 1)
			// not bothering checking that the links as those are managed in the FSM and tested elsewhere
			require.Nil(t, ns.DeletedAt)

			_, policy, err := s1.fsm.State().ACLPolicyGetByName(nil, "namespace-management", &acl.EnterpriseMeta{
				Namespace: "created" + suffix2,
				Partition: "part1",
			})
			require.NoError(t, err)
			require.NotNil(t, policy)
			require.Equal(t, "created"+suffix2, policy.Namespace)
			require.Equal(t, "part1", policy.Partition)
			require.Equal(t, structs.ACLPolicyNamespaceManagement, policy.Rules)
		})

		t.Run("Create in partition ACL allowed and infer Partition from Token", func(t *testing.T) {
			var out pbnamespace.Namespace
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args3, &out)
			require.NoError(t, err)

			// NOTE: only doing the extensive verification on the full-acl-grant testcase here

			// ensure this gets normalized to lowercase
			require.Equal(t, "created"+suffix3, out.Name)
			require.Equal(t, "part1", out.Partition)
			require.NotEqual(t, uint64(0), out.CreateIndex)
			require.NotEqual(t, uint64(0), out.ModifyIndex)

			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
				Value:          "created" + suffix3,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
			})
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.Nil(t, ns.ACLs)
			// not bothering checking that the links as those are managed in the FSM and tested elsewhere
			require.Nil(t, ns.DeletedAt)

			_, policy, err := s1.fsm.State().ACLPolicyGetByName(nil, "namespace-management", &acl.EnterpriseMeta{
				Namespace: "created" + suffix3,
				Partition: "part1",
			})
			require.NoError(t, err)
			require.NotNil(t, policy)
			require.Equal(t, "created"+suffix3, policy.Namespace)
			require.Equal(t, "part1", policy.Partition)
			require.Equal(t, structs.ACLPolicyNamespaceManagement, policy.Rules)
		})
	})

	t.Run("Create Deleted", func(t *testing.T) {
		var out pbnamespace.Namespace
		dtime := time.Now().UTC()

		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:      "create-deleted",
				DeletedAt: timestamppb.New(dtime),
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Cannot set the DeletedAt attribute")
	})

	t.Run("Create in Deleted Partition", func(t *testing.T) {
		var out pbnamespace.Namespace

		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:      "create-deleted",
				Partition: "deleted",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.Error(t, err)
		testutil.RequireErrorContains(t, err, `cannot insert namespace into invalid partition: Partition "deleted" is currently being deleted`)
	})

	t.Run("No Such ACL Policy", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name: "no-such-policy",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{
						{
							Name: "d17b6cbb-f0b5-48bb-a3da-ba4afe2f8bea",
						},
					},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL policy with name")
	})

	t.Run("No Such ACL Role", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name: "no-such-role",
				ACLs: &pbnamespace.NamespaceACLConfig{
					RoleDefaults: []*pbacl.ACLLink{
						{
							Name: "d17b6cbb-f0b5-48bb-a3da-ba4afe2f8bea",
						},
					},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		require.Error(t, err)
		require.Contains(t, err.Error(), "No such ACL role with name")
	})

	t.Run("Updated", func(t *testing.T) {
		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "foo",
				Description: "updated foo namespace",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{{Name: "operator-read"}},
					RoleDefaults:   []*pbacl.ACLLink{{Name: "role1"}},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)

		require.NoError(t, err)
		require.Equal(t, "foo", out.Name)
		require.Equal(t, "updated foo namespace", out.Description)
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo"})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "updated foo namespace", ns.Description)
		require.NotNil(t, ns.ACLs)
		require.Len(t, ns.ACLs.PolicyDefaults, 1)
		require.Len(t, ns.ACLs.RoleDefaults, 1)
		// not bothering checking that the links as those are managed in the FSM and tested elsewhere
		require.Nil(t, ns.DeletedAt)

		t.Run("Mark as deleted and attempt to recreate", func(t *testing.T) {
			{ // mark as deleted
				var out struct{}
				args := pbnamespace.NamespaceDeleteRequest{
					Name:             "foo",
					TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
					WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
				}
				require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out))
			}

			// recreate
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name: "foo",
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			testutil.RequireErrorContains(t, err, `Namespace "foo" has been marked for deletion and cannot be recreated until the deletion has finished`)
		})
	})

	t.Run("Try to update a marked-as-deleted namespace", func(t *testing.T) {
		testutil.RunStep(t, "create a namespace", func(t *testing.T) {
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name: "deleted",
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			require.NoError(t, err)
		})
		testutil.RunStep(t, "mark the namespace as deleted", func(t *testing.T) {
			var out struct{}
			args := pbnamespace.NamespaceDeleteRequest{
				Name:             "deleted",
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)
			require.NoError(t, err)
		})
		testutil.RunStep(t, "update that namespace", func(t *testing.T) {
			var out pbnamespace.Namespace
			args := pbnamespace.NamespaceWriteRequest{
				Namespace: &pbnamespace.Namespace{
					Name:        "deleted",
					Description: "my update",
				},
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
			testutil.RequireErrorContains(t, err, `Namespace "deleted" has been marked for deletion and cannot be recreated until the deletion has finished`)
		})
	})

	t.Run("Create with policy defaults not authorized", func(t *testing.T) {
		suffix := nextSuffix()

		var out pbnamespace.Namespace
		args := pbnamespace.NamespaceWriteRequest{
			Namespace: &pbnamespace.Namespace{
				Name:        "CrEaTeD" + suffix,
				Description: "created",
				ACLs: &pbnamespace.NamespaceACLConfig{
					PolicyDefaults: []*pbacl.ACLLink{{Name: "operator-read"}},
					RoleDefaults:   []*pbacl.ACLLink{{Name: "role1"}},
				},
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenNamespaceWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Write", &args, &out)
		require.Error(t, err)
		require.True(t, acl.IsErrPermissionDenied(err))
	})
}

func TestNamespaceRPC_Delete(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// This test will use a shared server for all of the subtests
	// It is important that the subtests are not parallelized
	// in order for this function to remain for the lifetime of all
	// subtests.

	// Going to enable ACLs here as some tests will require them.
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// Stop the background routines to finalize partition and namespace deletes
	// so we have some marked-as-deleted-but-not-yet-deleted stuff linger for a
	// long time during the test.
	<-s1.leaderRoutineManager.Stop(namespaceDeletionRoutineName)
	<-s1.leaderRoutineManager.Stop(partitionDeletionRoutineName)

	// inject common ACL stuff
	insertTestNamespaceACLResources(t, s1)

	// inject some namespaces that we can read back
	insertTestNamespaces(t, s1, "")

	testutil.RunStep(t, "create one retained partition", func(t *testing.T) {
		partitionClient := testPartitionClient(t, s1)

		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name: "part1",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		})
		require.NoError(t, err)

		// Also insert some data before marking it for deletion.
		insertTestNamespaces(t, s1, "part1")
	})

	testutil.RunStep(t, "create and mark a partition as deleted", func(t *testing.T) {
		partitionClient := testPartitionClient(t, s1)

		_, err := partitionClient.Write(context.Background(), &pbpartition.PartitionWriteRequest{
			Partition: &pbpartition.Partition{
				Name: "deleted",
			},
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		})
		require.NoError(t, err)

		// Also insert some data before marking it for deletion.
		insertTestNamespaces(t, s1, "deleted")

		_, err = partitionClient.Delete(context.Background(), &pbpartition.PartitionDeleteRequest{
			Name:             "deleted",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
		})
		require.NoError(t, err)

		// NOTE: this operation will cause all of the namespaces in this
		// partition to be marked as deleted.
		//
		// Just for our own tracking purposes, verify that.
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "deleted"},
		})
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.False(t, ns.IsActive())
	})

	var lastID int
	nextSuffix := func() string {
		lastID++
		return strconv.Itoa(lastID)
	}

	t.Run("ACL Denied", func(t *testing.T) {
		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, nil))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorReadSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("ACL Denied - delete with namespace:read", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "read"
			}`)

		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, func(ns *pbnamespace.Namespace) {
			ns.Partition = "part1"
		}))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			Partition:        "part1",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "Permission denied")
	})

	t.Run("ACL Not Found", func(t *testing.T) {
		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, nil))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: "aa7b1635-a151-4a25-ba3d-1ba75bbdd881"},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "ACL not found")
	})

	t.Run("Delete", func(t *testing.T) {
		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, nil))

		testutil.RunStep(t, "the first time", func(t *testing.T) {
			var out struct{}
			args := pbnamespace.NamespaceDeleteRequest{
				Name:             "foo" + suffix,
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

			require.NoError(t, err)
			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{Value: "foo" + suffix})
			require.NoError(t, err)
			require.False(t, ns.IsActive())
		})
		testutil.RunStep(t, "again", func(t *testing.T) {
			var out struct{}
			args := pbnamespace.NamespaceDeleteRequest{
				Name:             "foo" + suffix,
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

			require.NoError(t, err)
			_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
				Value: "foo" + suffix,
			})
			require.NoError(t, err)
			require.False(t, ns.IsActive())
		})
	})

	t.Run("Delete in Partition", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "default", "default", `
			partition "part1" {
				namespace_prefix "" {
					policy = "write"
				}
			}`)

		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, func(ns *pbnamespace.Namespace) {
			ns.Partition = "part1"
		}))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			Partition:        "part1",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.NoError(t, err)
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
			Value:          "foo" + suffix,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
		})
		require.NoError(t, err)
		require.True(t, ns == nil || !ns.IsActive())
	})

	t.Run("Delete in Partition and infer Partition from Token ", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "part1", "default", `
			namespace_prefix "" {
				policy = "write"
			}`)

		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, func(ns *pbnamespace.Namespace) {
			ns.Partition = "part1"
		}))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.NoError(t, err)
		_, ns, err := s1.fsm.State().NamespaceRead(nil, state.Query{
			Value:          "foo" + suffix,
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "part1"},
		})
		require.NoError(t, err)
		require.True(t, ns == nil || !ns.IsActive())
	})

	t.Run("Delete from deleted partition", func(t *testing.T) {
		suffix := nextSuffix()

		require.NoError(t, upsertTestNamespace(codec, testNamespaceRootToken, "dc1", "foo"+suffix, nil))

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "foo" + suffix,
			Partition:        "deleted",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)
		require.NoError(t, err)
		// The reason this works is because the partition delete causes this to
		// be marked as eligible for deletion.
	})

	t.Run("Default Namespace", func(t *testing.T) {
		t.Run("In Default Partition", func(t *testing.T) {
			var out struct{}
			args := pbnamespace.NamespaceDeleteRequest{
				Name:             pbnamespace.DefaultName,
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

			require.Error(t, err)
			require.Contains(t, err.Error(), "namespace is not allowed to be deleted")
		})
		t.Run("In Non-Default Partition", func(t *testing.T) {
			var out struct{}
			args := pbnamespace.NamespaceDeleteRequest{
				Name:             pbnamespace.DefaultName,
				Partition:        "part1",
				TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
				WriteRequest:     &pbcommon.WriteRequest{Token: testNamespaceRootToken},
			}
			err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

			require.Error(t, err)
			require.Contains(t, err.Error(), "namespace is not allowed to be deleted")
		})
	})

	t.Run("Cannot delete default namespace", func(t *testing.T) {
		tokenSecret := createPartitionedToken(t, s1, "default", "default", `
			partition "part1" {
				namespace_prefix "" {
					policy = "write"
				}
			}`)

		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             pbnamespace.DefaultName,
			Partition:        "part1",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: tokenSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "namespace is not allowed to be deleted")
	})

	t.Run("Reserved Namespaces", func(t *testing.T) {
		for _, reservedName := range []string{"system", "universal", "operator"} {
			t.Run(reservedName, func(t *testing.T) {
				var out struct{}
				args := pbnamespace.NamespaceDeleteRequest{
					Name:             reservedName,
					TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
					WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
				}
				err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

				require.Error(t, err)
				require.Contains(t, err.Error(), "reserved for future internal use")
			})
		}
	})

	t.Run("No Such Namespace", func(t *testing.T) {
		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "not-found",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.NoError(t, err)
	})

	t.Run("Invalid Namespace Name", func(t *testing.T) {
		var out struct{}
		args := pbnamespace.NamespaceDeleteRequest{
			Name:             "_foo_",
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			WriteRequest:     &pbcommon.WriteRequest{Token: testTokenOperatorWriteSecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.Delete", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "is not a valid DNS hostname")
	})
}

func TestNamespaceRPC_List(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	t.Parallel()

	// This test will use a shared server for all of the subtests
	// It is important that the subtests are not parallelized
	// in order for this function to remain for the lifetime of all
	// subtests.

	// Going to enable ACLs here as some tests will require them.
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.ACLsEnabled = true
		c.ACLInitialManagementToken = testNamespaceRootToken
		c.ACLResolverSettings.ACLDefaultPolicy = "deny"
		c.Build = "1.7.0"
	})

	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	// inject common ACL stuff
	insertTestNamespaceACLResources(t, s1)

	// inject some namespaces that we can read back
	insertTestNamespaces(t, s1, "")

	t.Run("NonBlocking", func(t *testing.T) {
		var out pbnamespace.NamespacesResponse
		args := pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenOperatorReadSecret},
		}
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out))

		require.Len(t, out.Namespaces, 3)
		require.Equal(t, "bar", out.Namespaces[0].Name)
		require.Equal(t, "bar", out.Namespaces[0].Description)
		require.NotNil(t, out.Namespaces[0].ACLs)
		require.Len(t, out.Namespaces[0].ACLs.PolicyDefaults, 1)
		require.Equal(t, out.Namespaces[0].ACLs.PolicyDefaults[0].ID, testPolicyOperatorReadID)
		require.Equal(t, out.Namespaces[0].ACLs.PolicyDefaults[0].Name, "operator-read")
		require.Len(t, out.Namespaces[0].ACLs.RoleDefaults, 1)
		require.Equal(t, out.Namespaces[0].ACLs.RoleDefaults[0].ID, testRoleReadID)
		require.Equal(t, out.Namespaces[0].ACLs.RoleDefaults[0].Name, "role1")
		require.Equal(t, "default", out.Namespaces[1].Name)
		require.Equal(t, "This is the default namespace", out.Namespaces[1].Description)
		require.Nil(t, out.Namespaces[1].ACLs)
		require.Equal(t, "foo", out.Namespaces[2].Name)
		require.Equal(t, "foo", out.Namespaces[2].Description)
		require.Nil(t, out.Namespaces[2].ACLs)
	})

	t.Run("ACL Filtered", func(t *testing.T) {
		var out pbnamespace.NamespacesResponse
		args := pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenACLDenySecret},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out)

		require.NoError(t, err)
		// this token shouldn't have permissions on anything - however a token always has
		// implicit permissions to read/list its own namespace.
		require.Len(t, out.Namespaces, 1)
		require.True(t, out.QueryMeta.ResultsFilteredByACLs, "ResultsFilteredByACLs should be true")

		out.Reset()
		args = pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: testTokenNSServiceReadSecret},
		}
		err = msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out)

		require.NoError(t, err)
		// policy has service:read in the foo namespace and exists in the default namespace
		require.Len(t, out.Namespaces, 2)
	})

	t.Run("Anonymous Token Disallowed", func(t *testing.T) {
		var out pbnamespace.NamespacesResponse
		args := pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out)

		require.NoError(t, err)
		// this token shouldn't have permissions on anything - however a token always has
		// implicit permissions to read/list its own namespace.
		require.Len(t, out.Namespaces, 0)
		require.False(t, out.QueryMeta.ResultsFilteredByACLs, "ResultsFilteredByACLs shouldn't be set for unauthenticated clients")
	})

	t.Run("ACL Not Found", func(t *testing.T) {
		var out pbnamespace.NamespaceResponse
		args := pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions:     &pbcommon.QueryOptions{Token: "aa7b1635-a151-4a25-ba3d-1ba75bbdd881"},
		}
		err := msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out)

		require.Error(t, err)
		require.Contains(t, err.Error(), "ACL not found")
	})

	t.Run("Blocking", func(t *testing.T) {

		index, _, err := s1.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
		require.NoError(t, err)

		var out pbnamespace.NamespacesResponse
		args := pbnamespace.NamespaceListRequest{
			TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: "dc1"},
			QueryOptions: &pbcommon.QueryOptions{
				Token:         testTokenOperatorReadSecret,
				MinQueryIndex: index,
				MaxQueryTime:  durationpb.New(time.Second),
			},
		}

		time.AfterFunc(250*time.Millisecond, func() {
			s1.raftApplyProtobuf(structs.NamespaceWriteRequestType, &pbnamespace.NamespaceRaftWriteRequest{
				Namespaces: []*pbnamespace.Namespace{
					{
						Name:        "foo",
						Description: "Updated",
					},
				},
			})
		})
		require.NoError(t, msgpackrpc.CallWithCodec(codec, "Namespace.List", &args, &out))
		require.Len(t, out.Namespaces, 3)
		for _, ns := range out.Namespaces {
			if ns.Name == "foo" {
				require.Equal(t, "Updated", ns.Description, "Namespace.Read became unblocked too early")
				break
			}
		}
	})
}

func createPartitionedToken(t *testing.T, srv *Server, partition, namespace, rules string) string {
	t.Helper()
	codec := rpcClient(t, srv)
	defer codec.Close()
	tok, err := upsertTestTokenWithPolicyRulesInEntMeta(codec, testNamespaceRootToken, "dc1", rules,
		&acl.EnterpriseMeta{
			Partition: partition,
			Namespace: namespace,
		})
	require.NoError(t, err)
	return tok.SecretID
}
