//go:build consulent

package peering_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/state"
	external "github.com/hashicorp/consul/agent/grpc-external"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpeering"
	"github.com/hashicorp/consul/proto/private/prototest"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

var (
	testPolicyPeeringReadAllPartitionsID         = "b7ce3c35-cde9-42f2-ab6c-12f8c64b9d2b"
	testTokenSecretPeeringReadAllPartitionsID    = "570bdefc-66fa-4c14-a5e0-e833d3ea6dc7"
	testPolicyPeeringReadDefaultPartitionID      = "7fe0edcd-5c8a-4c8e-bb30-73acf7457ea5"
	testTokenSecretPeeringReadDefaultPartitionID = "936e0a44-3b00-4342-8824-acd662755592"
)

func TestPeeringService_Read_Partition(t *testing.T) {
	s := newTestServer(t, nil)

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	p := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(10, &pbpeering.PeeringWriteRequest{Peering: p}))
	p1 := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "part1",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(11, &pbpeering.PeeringWriteRequest{Peering: p1}))

	client := pbpeering.NewPeeringServiceClient(s.ClientConn(t))

	type testcase struct {
		name      string
		req       *pbpeering.PeeringReadRequest
		expect    *pbpeering.PeeringReadResponse
		expectErr string
	}
	run := func(t *testing.T, tc testcase) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		resp, err := client.PeeringRead(ctx, tc.req)
		if tc.expectErr != "" {
			require.Contains(t, err.Error(), tc.expectErr)
			return
		}
		require.NoError(t, err)
		prototest.AssertDeepEqual(t, tc.expect, resp)
	}
	tcs := []testcase{
		{
			name:   "partition is inferred",
			req:    &pbpeering.PeeringReadRequest{Name: "foo"},
			expect: &pbpeering.PeeringReadResponse{Peering: p},
		},
		{
			name:   "requesting default partition works",
			req:    &pbpeering.PeeringReadRequest{Name: "foo", Partition: "default"},
			expect: &pbpeering.PeeringReadResponse{Peering: p},
		},
		{
			name:   "returns foo part1",
			req:    &pbpeering.PeeringReadRequest{Name: "foo", Partition: "part1"},
			expect: &pbpeering.PeeringReadResponse{Peering: p1},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestPeeringService_List_Partition(t *testing.T) {
	s := newTestServer(t, nil)

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	p := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(10, &pbpeering.PeeringWriteRequest{Peering: p}))
	p1 := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "part1",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(11, &pbpeering.PeeringWriteRequest{Peering: p1}))

	client := pbpeering.NewPeeringServiceClient(s.ClientConn(t))

	type testcase struct {
		name      string
		req       *pbpeering.PeeringListRequest
		expect    *pbpeering.PeeringListResponse
		expectErr string
	}
	run := func(t *testing.T, tc testcase) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		resp, err := client.PeeringList(ctx, tc.req)
		if tc.expectErr != "" {
			require.Contains(t, err.Error(), tc.expectErr)
			return
		}

		require.NoError(t, err)
		peerLessByIndex := func(a, b int) bool {
			return resp.Peerings[a].CreateIndex < resp.Peerings[b].CreateIndex
		}
		sort.Slice(resp.Peerings, peerLessByIndex)
		prototest.AssertDeepEqual(t, tc.expect, resp)
	}
	tcs := []testcase{
		{
			name: "partition is inferred",
			req:  &pbpeering.PeeringListRequest{},
			expect: &pbpeering.PeeringListResponse{
				Peerings:       []*pbpeering.Peering{p},
				OBSOLETE_Index: 10,
			},
			expectErr: "",
		},
		{
			name: "requesting default partition works",
			req:  &pbpeering.PeeringListRequest{Partition: "default"},
			expect: &pbpeering.PeeringListResponse{
				Peerings:       []*pbpeering.Peering{p},
				OBSOLETE_Index: 10,
			},
			expectErr: "",
		},
		{
			name: "returns foo part1",
			req:  &pbpeering.PeeringListRequest{Partition: "part1"},
			expect: &pbpeering.PeeringListResponse{
				Peerings:       []*pbpeering.Peering{p1},
				OBSOLETE_Index: 11,
			},
			expectErr: "",
		},
		{
			name: "wildcard queries return data from all partitions",
			req:  &pbpeering.PeeringListRequest{Partition: "*"},
			expect: &pbpeering.PeeringListResponse{
				Peerings:       []*pbpeering.Peering{p, p1},
				OBSOLETE_Index: 11,
			},
			expectErr: "",
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestPeeringService_List_AclFilteredPartitions(t *testing.T) {
	s := newTestServer(t, func(conf *consul.Config) {
		conf.ACLsEnabled = true
		conf.ACLResolverSettings.ACLDefaultPolicy = acl.PolicyDeny
	})

	store := s.Server.FSM().State()
	upsertPartitionACLs(t, store)

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	p := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(10, &pbpeering.PeeringWriteRequest{Peering: p}))
	p1 := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "part1",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
		StreamStatus:        &pbpeering.StreamStatus{},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(11, &pbpeering.PeeringWriteRequest{Peering: p1}))

	client := pbpeering.NewPeeringServiceClient(s.ClientConn(t))

	type testcase struct {
		name      string
		req       *pbpeering.PeeringListRequest
		token     string
		expect    *pbpeering.PeeringListResponse
		expectErr string
	}
	run := func(t *testing.T, tc testcase) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		ctx, err := external.ContextWithQueryOptions(ctx, structs.QueryOptions{Token: tc.token})
		require.NoError(t, err)

		resp, err := client.PeeringList(ctx, tc.req)
		if err != nil && tc.expectErr != "" {
			require.Contains(t, err.Error(), tc.expectErr)
			return
		}
		require.NoError(t, err)

		peerLessByIndex := func(a, b int) bool {
			return resp.Peerings[a].CreateIndex < resp.Peerings[b].CreateIndex
		}
		sort.Slice(resp.Peerings, peerLessByIndex)
		prototest.AssertDeepEqual(t, tc.expect, resp)
	}
	tcs := []testcase{
		{
			name:      "no wildcard access for default partition limited token",
			req:       &pbpeering.PeeringListRequest{Partition: "*"},
			token:     testTokenSecretPeeringReadDefaultPartitionID,
			expectErr: "lacks permission 'peering:read'",
		},
		{
			name:  "wildcard queries work for all-partition token",
			req:   &pbpeering.PeeringListRequest{Partition: "*"},
			token: testTokenSecretPeeringReadAllPartitionsID,
			expect: &pbpeering.PeeringListResponse{
				Peerings:       []*pbpeering.Peering{p, p1},
				OBSOLETE_Index: 11,
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestPeeringService_Enterprise_TrustBundleRead_ACLEnforcement(t *testing.T) {
	// TODO(peering): see note on newTestServer, refactor to not use this
	s := newTestServer(t, func(conf *consul.Config) {
		conf.ACLsEnabled = true
		conf.ACLResolverSettings.ACLDefaultPolicy = acl.PolicyDeny
	})
	store := s.Server.FSM().State()

	var (
		serviceWriteNamespacedPolicy = "dfa74c26-93ab-417e-8911-060c6e7e2376"
		serviceWriteNamespacedToken  = "726d5f8c-2e94-49e5-8acc-21854ca7e8e9"

		policies = structs.ACLPolicies{
			{
				ID:    serviceWriteNamespacedPolicy,
				Name:  "service-write-ns",
				Rules: `namespace "ns" { service "api" { policy = "write" } }`,
			},
		}

		tokens = structs.ACLTokens{
			&structs.ACLToken{
				AccessorID:  "2992fcd7-3bc8-4fa1-a8d2-1a7aca75f5b6",
				SecretID:    serviceWriteNamespacedToken,
				Description: "service write in a non-default namespace",
				Policies: []structs.ACLTokenPolicyLink{
					{
						ID: serviceWriteNamespacedPolicy,
					},
				},
			},
		}
	)
	require.NoError(t, store.ACLPolicyBatchSet(100, policies))
	require.NoError(t, store.ACLTokenBatchSet(101, tokens, state.ACLTokenSetOptions{}))

	// Insert peering and trust bundle directly to state store.
	_ = setupTestPeering(t, store, "my-peering", 10)

	bundle := &pbpeering.PeeringTrustBundle{
		TrustDomain: "peer1.com",
		PeerName:    "my-peering",
		RootPEMs:    []string{"peer1-root-1"},
	}
	require.NoError(t, store.PeeringTrustBundleWrite(11, bundle))

	client := pbpeering.NewPeeringServiceClient(s.ClientConn(t))

	type testcase struct {
		name      string
		req       *pbpeering.TrustBundleReadRequest
		token     string
		expect    *pbpeering.PeeringTrustBundle
		expectErr string
	}
	run := func(t *testing.T, tc testcase) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		options := structs.QueryOptions{Token: tc.token}
		ctx, err := external.ContextWithQueryOptions(ctx, options)
		require.NoError(t, err)
		resp, err := client.TrustBundleRead(ctx, tc.req)
		if tc.expectErr != "" {
			require.Contains(t, err.Error(), tc.expectErr)
			return
		}
		require.NoError(t, err)
		prototest.AssertDeepEqual(t, tc.expect, resp.Bundle)
	}
	tcs := []testcase{
		{
			name: "with service write token non-default namespace",
			req: &pbpeering.TrustBundleReadRequest{
				Name: "my-peering",
			},
			token:  serviceWriteNamespacedToken,
			expect: bundle,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

// This test ensures we can handle requests for a service in a non-default namespace.
func TestPeeringService_TrustBundleListByService_Namespaced(t *testing.T) {
	s := newTestServer(t, nil)
	store := s.Server.FSM().State()

	var lastIdx uint64 = 10

	p := &pbpeering.Peering{
		ID:                  testUUID(t),
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_ESTABLISHING,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
	}
	lastIdx++
	require.NoError(t, s.Server.FSM().State().PeeringWrite(lastIdx, &pbpeering.PeeringWriteRequest{Peering: p}))

	lastIdx++
	require.NoError(t, store.PeeringTrustBundleWrite(lastIdx, &pbpeering.PeeringTrustBundle{
		TrustDomain: "foo.com",
		PeerName:    "foo",
		Partition:   "default",
		RootPEMs:    []string{"foo-root-1"},
	}))

	lastIdx++
	require.NoError(t, store.EnsureNode(lastIdx, &structs.Node{
		Node: "my-node", Address: "127.0.0.1",
	}))

	lastIdx++
	require.NoError(t, store.NamespaceWrite(lastIdx, &pbnamespace.Namespace{Name: "my-ns"}, false))

	entMeta := acl.NewEnterpriseMetaWithPartition("default", "my-ns")

	lastIdx++
	require.NoError(t, store.EnsureService(lastIdx, "my-node", &structs.NodeService{
		ID:             "api",
		Service:        "api",
		Port:           8000,
		EnterpriseMeta: entMeta,
	}))

	entry := structs.ExportedServicesConfigEntry{
		Name: "default",
		Services: []structs.ExportedService{
			{
				Name:      "api",
				Namespace: "my-ns",
				Consumers: []structs.ServiceConsumer{
					{Peer: "foo"},
				},
			},
			{
				Name:      "api",
				Namespace: "other-ns",
				Consumers: []structs.ServiceConsumer{
					{Peer: "bad"},
				},
			},
		},
	}
	lastIdx++
	require.NoError(t, store.EnsureConfigEntry(lastIdx, &entry))

	client := pbpeering.NewPeeringServiceClient(s.ClientConn(t))

	req := pbpeering.TrustBundleListByServiceRequest{
		ServiceName: "api",
		Namespace:   "my-ns",
	}
	resp, err := client.TrustBundleListByService(context.Background(), &req)
	require.NoError(t, err)
	require.Len(t, resp.Bundles, 1)
	require.Equal(t, []string{"foo-root-1"}, resp.Bundles[0].RootPEMs)
}

func upsertPartitionACLs(t *testing.T, store *state.Store) {

	require.NoError(t, store.ACLPolicySet(1, &structs.ACLPolicy{
		ID:   testPolicyPeeringReadAllPartitionsID,
		Name: "peering-read-all",
		Rules: `partition_prefix "" {
	 peering = "read"
	}`,
	}))

	require.NoError(t, store.ACLTokenSet(2, &structs.ACLToken{
		AccessorID:  "c3c4d609-4505-42ef-bb07-217d01b63446",
		SecretID:    testTokenSecretPeeringReadAllPartitionsID,
		Description: "peering-read-all",
		Policies: []structs.ACLTokenPolicyLink{
			{
				ID: testPolicyPeeringReadAllPartitionsID,
			},
		},
	}))

	require.NoError(t, store.ACLPolicySet(3, &structs.ACLPolicy{
		ID:    testPolicyPeeringReadDefaultPartitionID,
		Name:  "partition-default-peering-read",
		Rules: `peering = "read"`,
	}))

	require.NoError(t, store.ACLTokenSet(4, &structs.ACLToken{
		AccessorID:  "e55dbfef-c7f5-4d47-ac27-b0ae49225e91",
		SecretID:    testTokenSecretPeeringReadDefaultPartitionID,
		Description: "partition-default-peering-read",
		Policies: []structs.ACLTokenPolicyLink{
			{
				ID: testPolicyPeeringReadDefaultPartitionID,
			},
		},
	}))
}

func TestPeeringService_RemoteInfo(t *testing.T) {
	s1Locality := &structs.Locality{
		Region: "us-west-1",
		Zone:   "us-west-1a",
	}
	s1 := newTestServer(t, func(c *consul.Config) {
		c.Datacenter = "dc1"
		c.PrimaryDatacenter = "dc1"
		c.GRPCTLSPort = freeport.GetOne(t)
		c.Locality = s1Locality
	})
	client1 := pbpeering.NewPeeringServiceClient(s1.ClientConn(t))

	s2Locality := &structs.Locality{
		Region: "us-west-2",
		Zone:   "us-west-2a",
	}
	s2 := newTestServer(t, func(c *consul.Config) {
		c.Datacenter = "dc2"
		c.PrimaryDatacenter = "dc2"
		c.GRPCTLSPort = freeport.GetOne(t)
		c.Locality = s2Locality
	})
	client2 := pbpeering.NewPeeringServiceClient(s2.ClientConn(t))

	var tokenResp *pbpeering.GenerateTokenResponse
	testutil.RunStep(t, "peering token has correct remote info", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)
		// Generate a peering token for s2
		var err error
		tokenResp, err = client1.GenerateToken(ctx, &pbpeering.GenerateTokenRequest{
			PeerName:  "my-peer-s2",
			Partition: "test-part1",
		})
		require.NoError(t, err)

		// Check individual values, ignoring the create/modify indexes.
		tokenJSON, err := base64.StdEncoding.DecodeString(tokenResp.PeeringToken)
		require.NoError(t, err)

		var token structs.PeeringToken
		require.NoError(t, json.Unmarshal(tokenJSON, &token))

		require.Equal(t, "dc1", token.Remote.Datacenter)
		require.Equal(t, "test-part1", token.Remote.Partition)
		require.Equal(t, s1Locality, token.Remote.Locality)
	})

	testutil.RunStep(t, "peering dialer has the correct remote info", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		_, err := client2.Establish(ctx, &pbpeering.EstablishRequest{
			PeerName:     "my-peer-s1",
			Partition:    "test-part2",
			PeeringToken: tokenResp.PeeringToken,
		})
		require.NoError(t, err)

		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)

		// Read the expected peering at s2 to validate it
		resp, err := client2.PeeringRead(ctx, &pbpeering.PeeringReadRequest{
			Name:      "my-peer-s1",
			Partition: "test-part2",
		})
		require.NoError(t, err)

		require.Equal(t, "my-peer-s1", resp.Peering.Name)
		require.Equal(t, "dc1", resp.Peering.Remote.Datacenter)
		require.Equal(t, "test-part1", resp.Peering.Remote.Partition)
		require.Equal(t, pbcommon.LocalityToProto(s1Locality), resp.Peering.Remote.Locality)
	})

	testutil.RunStep(t, "peering acceptor has the correct remote info", func(t *testing.T) {
		// Retry fetching the until the peering is active in the acceptor.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		t.Cleanup(cancel)
		var p *pbpeering.PeeringReadResponse
		var err error
		retry.Run(t, func(r *retry.R) {
			p, err = client1.PeeringRead(ctx, &pbpeering.PeeringReadRequest{
				Name:      "my-peer-s2",
				Partition: "test-part1",
			})
			require.NoError(r, err)
			require.NotNil(r, p)
			require.NotNil(r, p.Peering)
			require.Equal(r, pbpeering.PeeringState_ACTIVE, p.Peering.State)
		})
		// Ensure that the acceptor's remote info contains the dialer's dc.
		require.Equal(t, "dc2", p.Peering.Remote.Datacenter)
		require.Equal(t, "test-part2", p.Peering.Remote.Partition)
		require.Equal(t, pbcommon.LocalityToProto(s2Locality), p.Peering.Remote.Locality)
	})
}
