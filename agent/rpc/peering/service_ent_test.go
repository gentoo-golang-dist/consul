//go:build consulent
// +build consulent

package peering_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpeering"
	"github.com/hashicorp/consul/proto/prototest"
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
		prototest.AssertDeepEqual(t, tc.expect, resp)
	}
	tcs := []testcase{
		{
			name: "partition is inferred",
			req:  &pbpeering.PeeringListRequest{},
			expect: &pbpeering.PeeringListResponse{
				Peerings: []*pbpeering.Peering{p},
			},
			expectErr: "",
		},
		{
			name: "requesting default partition works",
			req:  &pbpeering.PeeringListRequest{Partition: "default"},
			expect: &pbpeering.PeeringListResponse{
				Peerings: []*pbpeering.Peering{p},
			},
			expectErr: "",
		},
		{
			name: "returns foo part1",
			req:  &pbpeering.PeeringListRequest{Partition: "part1"},
			expect: &pbpeering.PeeringListResponse{
				Peerings: []*pbpeering.Peering{p1},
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
					{PeerName: "foo"},
				},
			},
			{
				Name:      "api",
				Namespace: "other-ns",
				Consumers: []structs.ServiceConsumer{
					{PeerName: "bad"},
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
