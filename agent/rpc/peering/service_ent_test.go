//go:build consulent
// +build consulent

package peering_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/proto/pbpeering"
	"github.com/hashicorp/consul/proto/prototest"
)

func TestPeeringService_Read_Partition(t *testing.T) {
	s := newTestServer(t, nil)

	// Insert peerings directly to state store.
	// Note that the state store holds reference to the underlying
	// variables; do not modify them after writing.
	p := &pbpeering.Peering{
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_INITIAL,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(10, p))
	p1 := &pbpeering.Peering{
		Name:                "foo",
		Partition:           "part1",
		State:               pbpeering.PeeringState_INITIAL,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(11, p1))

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
		Name:                "foo",
		Partition:           "default",
		State:               pbpeering.PeeringState_INITIAL,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(10, p))
	p1 := &pbpeering.Peering{
		Name:                "foo",
		Partition:           "part1",
		State:               pbpeering.PeeringState_INITIAL,
		PeerCAPems:          nil,
		PeerServerName:      "test",
		PeerServerAddresses: []string{"addr1"},
	}
	require.NoError(t, s.Server.FSM().State().PeeringWrite(11, p1))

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
