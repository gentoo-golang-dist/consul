//go:build consulent
// +build consulent

package peerstream

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
)

func TestHealthSnapshot_Enterprise(t *testing.T) {
	type testcase struct {
		name   string
		in     []structs.CheckServiceNode
		expect *healthSnapshot
	}

	run := func(t *testing.T, tc testcase) {
		snap := newHealthSnapshot(tc.in, "imported", "my-peer")
		require.Equal(t, tc.expect, snap)
	}

	newNode := func(id, name, partition, peerName string) *structs.Node {
		return &structs.Node{
			ID:        types.NodeID(id),
			Node:      name,
			Partition: partition,
			PeerName:  peerName,
		}
	}

	newService := func(id string, port int, partition, peerName string) *structs.NodeService {
		return &structs.NodeService{
			ID:      id,
			Service: "xyz",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: partition,
				Namespace: "other",
			},
			PeerName: peerName,
			Port:     port,
		}
	}

	newCheck := func(node, svcID, partition, peerName string) *structs.HealthCheck {
		return &structs.HealthCheck{
			Node:        node,
			ServiceID:   svcID,
			ServiceName: "xyz",
			CheckID:     types.CheckID(svcID + ":check"),
			Name:        "check",
			EnterpriseMeta: acl.EnterpriseMeta{
				Partition: partition,
				Namespace: "other",
			},
			PeerName: peerName,
			Status:   "passing",
		}
	}

	expectEntMeta := &acl.EnterpriseMeta{
		Partition: "imported",
		Namespace: "other",
	}

	cases := []testcase{
		{
			name: "single",
			in: []structs.CheckServiceNode{
				{
					Node:    newNode("abc-123", "abc", "original", ""),
					Service: newService("xyz-123", 8080, "original", ""),
					Checks: structs.HealthChecks{
						newCheck("abc", "xyz-123", "original", ""),
					},
				},
			},
			expect: &healthSnapshot{
				Nodes: map[types.NodeID]*nodeSnapshot{
					"abc-123": {
						Node: newNode("abc-123", "abc", "imported", "my-peer"),
						Services: map[structs.ServiceID]*serviceSnapshot{
							structs.NewServiceID("xyz-123", expectEntMeta): {
								Service: newService("xyz-123", 8080, "imported", "my-peer"),
								Checks: map[types.CheckID]*structs.HealthCheck{
									"xyz-123:check": newCheck("abc", "xyz-123", "imported", "my-peer"),
								},
							},
						},
					},
				},
			},
		},
		{
			name: "multiple",
			in: []structs.CheckServiceNode{
				{
					Node:    newNode("abc-123", "abc", "original", ""),
					Service: newService("xyz-123", 8080, "original", ""),
					Checks: structs.HealthChecks{
						newCheck("abc", "xyz-123", "original", ""),
					},
				},
				{
					Node:    newNode("abc-123", "abc", "original", ""),
					Service: newService("xyz-789", 8181, "original", ""),
					Checks: structs.HealthChecks{
						newCheck("abc", "xyz-789", "original", ""),
					},
				},
				{
					Node:    newNode("def-456", "def", "original", ""),
					Service: newService("xyz-456", 9090, "original", ""),
					Checks: structs.HealthChecks{
						newCheck("def", "xyz-456", "original", ""),
					},
				},
			},
			expect: &healthSnapshot{
				Nodes: map[types.NodeID]*nodeSnapshot{
					"abc-123": {
						Node: newNode("abc-123", "abc", "imported", "my-peer"),
						Services: map[structs.ServiceID]*serviceSnapshot{
							structs.NewServiceID("xyz-123", expectEntMeta): {
								Service: newService("xyz-123", 8080, "imported", "my-peer"),
								Checks: map[types.CheckID]*structs.HealthCheck{
									"xyz-123:check": newCheck("abc", "xyz-123", "imported", "my-peer"),
								},
							},
							structs.NewServiceID("xyz-789", expectEntMeta): {
								Service: newService("xyz-789", 8181, "imported", "my-peer"),
								Checks: map[types.CheckID]*structs.HealthCheck{
									"xyz-789:check": newCheck("abc", "xyz-789", "imported", "my-peer"),
								},
							},
						},
					},
					"def-456": {
						Node: newNode("def-456", "def", "imported", "my-peer"),
						Services: map[structs.ServiceID]*serviceSnapshot{
							structs.NewServiceID("xyz-456", expectEntMeta): {
								Service: newService("xyz-456", 9090, "imported", "my-peer"),
								Checks: map[types.CheckID]*structs.HealthCheck{
									"xyz-456:check": newCheck("def", "xyz-456", "imported", "my-peer"),
								},
							},
						},
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
