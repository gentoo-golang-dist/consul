// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package proxycfg

import (
	"time"

	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

func extraDiscoChainConfig(t testing.T, variation string, entMeta acl.EnterpriseMeta) ([]structs.ConfigEntry, []*pbpeering.Peering) {
	var (
		entries []structs.ConfigEntry
		peers   []*pbpeering.Peering
	)

	switch variation {
	case "failover-to-default-for-failover-sameness-group", "failover-to-sameness-group", "redirect-to-sameness-group":
		sg := &structs.SamenessGroupConfigEntry{
			Name:           "group-1",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(entMeta.PartitionOrDefault(), acl.NamespaceOrDefault("")),
			IncludeLocal:   true,
			Members: []structs.SamenessGroupMember{
				{Peer: "cluster-01"},
				{Peer: "cluster-02"},
			},
		}

		sr := &structs.ServiceResolverConfigEntry{
			Kind:           structs.ServiceResolver,
			Name:           "db",
			EnterpriseMeta: entMeta,
		}

		switch variation {
		case "failover-to-default-for-failover-sameness-group":
			sg.DefaultForFailover = true
			entries = append(entries, sg)
		case "failover-to-sameness-group":
			sr.Failover = map[string]structs.ServiceResolverFailover{
				"*": {
					SamenessGroup: "group-1",
				},
			}
			entries = append(entries, sg, sr)
		case "redirect-to-sameness-group":
			sr.Redirect = &structs.ServiceResolverRedirect{
				SamenessGroup: "group-1",
			}
			entries = append(entries, sg, sr)
		}

	case "order-by-locality-failover":
		peers = append(peers,
			&pbpeering.Peering{
				Name: "cluster-01",
				Remote: &pbpeering.RemoteInfo{
					Locality: &pbcommon.Locality{Region: "us-west-1"},
				},
			},
			&pbpeering.Peering{
				Name: "cluster-02",
				Remote: &pbpeering.RemoteInfo{
					Locality: &pbcommon.Locality{Region: "us-west-2"},
				},
			})
		cluster1Target := structs.ServiceResolverFailoverTarget{
			Peer: "cluster-01",
		}
		cluster2Target := structs.ServiceResolverFailoverTarget{
			Peer: "cluster-02",
		}

		entries = append(entries,
			&structs.ServiceResolverConfigEntry{
				Kind:           structs.ServiceResolver,
				Name:           "db",
				EnterpriseMeta: entMeta,
				ConnectTimeout: 33 * time.Second,
				RequestTimeout: 33 * time.Second,
				Failover: map[string]structs.ServiceResolverFailover{
					"*": {
						Policy: &structs.ServiceResolverFailoverPolicy{
							Mode:    "order-by-locality",
							Regions: []string{"us-west-2", "us-west-1"},
						},
						Targets: []structs.ServiceResolverFailoverTarget{
							cluster1Target,
							cluster2Target,
							{Service: "db-v2"},
						},
					},
				},
			},
		)
	case "locality-aware-routing":
		entries = append(entries,
			&structs.ServiceResolverConfigEntry{
				Kind:                 structs.ServiceResolver,
				Name:                 "db",
				EnterpriseMeta:       entMeta,
				ConnectTimeout:       33 * time.Second,
				RequestTimeout:       33 * time.Second,
				PrioritizeByLocality: &structs.ServiceResolverPrioritizeByLocality{Mode: "failover"},
			},
		)
	default:
		t.Fatalf("unexpected variation: %q", variation)
		return nil, nil
	}

	return entries, peers
}

func extraUpdateEvents(t testing.T, variation string, dbUID UpstreamID) []UpdateEvent {
	var events []UpdateEvent

	switch variation {
	case "failover-to-default-for-failover-sameness-group", "failover-to-sameness-group", "redirect-to-sameness-group":
		cluster1UID := UpstreamID{
			Name:           "db",
			Peer:           "cluster-01",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(dbUID.PartitionOrDefault(), dbUID.NamespaceOrDefault()),
		}
		cluster2UID := UpstreamID{
			Name:           "db",
			Peer:           "cluster-02",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(dbUID.PartitionOrDefault(), dbUID.NamespaceOrDefault()),
		}
		events = append(events,
			UpdateEvent{
				CorrelationID: "peer-trust-bundle:cluster-01",
				Result: &pbpeering.TrustBundleReadResponse{
					Bundle: &pbpeering.PeeringTrustBundle{
						PeerName:          "peer1",
						TrustDomain:       "peer1.domain",
						ExportedPartition: "peer1ap",
						RootPEMs:          []string{"peer1-root-1"},
					},
				},
			},
			UpdateEvent{
				CorrelationID: "peer-trust-bundle:cluster-02",
				Result: &pbpeering.TrustBundleReadResponse{
					Bundle: &pbpeering.PeeringTrustBundle{
						PeerName:          "peer2",
						TrustDomain:       "peer2.domain",
						ExportedPartition: "peer2ap",
						RootPEMs:          []string{"peer2-root-2"},
					},
				},
			},
			UpdateEvent{
				CorrelationID: "upstream-peer:" + cluster1UID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: structs.CheckServiceNodes{structs.TestCheckNodeServiceWithNameInPeer(t, "db", "dc1", "cluster-01", "10.40.1.1", false, cluster1UID.EnterpriseMeta)},
				},
			},
			UpdateEvent{
				CorrelationID: "upstream-peer:" + cluster2UID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: structs.CheckServiceNodes{structs.TestCheckNodeServiceWithNameInPeer(t, "db", "dc2", "cluster-02", "10.40.1.2", false, cluster2UID.EnterpriseMeta)},
				},
			},
		)
	case "order-by-locality-failover":
		cluster1UID := UpstreamID{
			Name:           "db",
			Peer:           "cluster-01",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(dbUID.PartitionOrDefault(), ""),
		}
		cluster2UID := UpstreamID{
			Name:           "db",
			Peer:           "cluster-02",
			EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(dbUID.PartitionOrDefault(), ""),
		}
		dbOpts := structs.DiscoveryTargetOpts{
			Service:    "db-v2",
			Namespace:  dbUID.NamespaceOrDefault(),
			Partition:  dbUID.PartitionOrDefault(),
			Datacenter: "dc1",
		}
		db2ChainID := structs.ChainID(dbOpts)

		events = append(events,
			UpdateEvent{
				CorrelationID: "upstream-target:" + db2ChainID + ":" + dbUID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: TestUpstreamNodesAlternate(t),
				},
			},
			UpdateEvent{
				CorrelationID: "peer-trust-bundle:cluster-01",
				Result: &pbpeering.TrustBundleReadResponse{
					Bundle: &pbpeering.PeeringTrustBundle{
						PeerName:          "peer1",
						TrustDomain:       "peer1.domain",
						ExportedPartition: "peer1ap",
						RootPEMs:          []string{"peer1-root-1"},
					},
				},
			},
			UpdateEvent{
				CorrelationID: "peer-trust-bundle:cluster-02",
				Result: &pbpeering.TrustBundleReadResponse{
					Bundle: &pbpeering.PeeringTrustBundle{
						PeerName:          "peer2",
						TrustDomain:       "peer2.domain",
						ExportedPartition: "peer2ap",
						RootPEMs:          []string{"peer2-root-2"},
					},
				},
			},
			UpdateEvent{
				CorrelationID: "upstream-peer:" + cluster1UID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: structs.CheckServiceNodes{structs.TestCheckNodeServiceWithNameInPeer(t, "db", "dc1", "cluster-01", "10.40.1.1", false, cluster1UID.EnterpriseMeta)},
				},
			},
			UpdateEvent{
				CorrelationID: "upstream-peer:" + cluster2UID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: structs.CheckServiceNodes{structs.TestCheckNodeServiceWithNameInPeer(t, "db", "dc2", "cluster-02", "10.40.1.2", false, cluster2UID.EnterpriseMeta)},
				},
			},
		)
	case "locality-aware-routing":
		csn1 := structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "node1-id",
				Node:       "node1",
				Address:    "10.10.10.10",
				Datacenter: "dc1",
				Locality: &structs.Locality{
					Region: "us-west-2",
					Zone:   "us-west-2b",
				},
			},
			Service: &structs.NodeService{
				Service: "web",
				Port:    1234,
				Locality: &structs.Locality{
					Region: "us-west-2",
					Zone:   "us-west-2a",
				},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:    "node1",
					CheckID: "serfHealth",
					Status:  "passing",
				},
				&structs.HealthCheck{
					Node:      "node1",
					ServiceID: "web",
					CheckID:   "web:check",
					Status:    "passing",
				},
			},
		}
		csn2 := structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "node2-id",
				Node:       "node2",
				Address:    "10.10.10.20",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "web",
				Port:    1234,
				Locality: &structs.Locality{
					Region: "us-west-1",
					Zone:   "us-west-1b",
				},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:    "node2",
					CheckID: "serfHealth",
					Status:  "passing",
				},
				&structs.HealthCheck{
					Node:      "node2",
					ServiceID: "web",
					CheckID:   "web:check",
					Status:    "passing",
				},
			},
		}
		csn3 := structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "node3-id",
				Node:       "node3",
				Address:    "10.10.10.30",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "web",
				Port:    1234,
				Locality: &structs.Locality{
					Region: "us-west-1",
					Zone:   "us-west-1a",
				},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:    "node3",
					CheckID: "serfHealth",
					Status:  "passing",
				},
				&structs.HealthCheck{
					Node:      "node3",
					ServiceID: "web",
					CheckID:   "web:check",
					Status:    "passing",
				},
			},
		}
		csn4 := structs.CheckServiceNode{
			Node: &structs.Node{
				ID:         "node4-id",
				Node:       "node4",
				Address:    "10.10.10.40",
				Datacenter: "dc1",
			},
			Service: &structs.NodeService{
				Service: "web",
				Port:    1234,
				Locality: &structs.Locality{
					Region: "us-west-1",
					Zone:   "us-west-1b",
				},
			},
			Checks: structs.HealthChecks{
				&structs.HealthCheck{
					Node:    "node4",
					CheckID: "serfHealth",
					Status:  "passing",
				},
				&structs.HealthCheck{
					Node:      "node4",
					ServiceID: "web",
					CheckID:   "web:check",
					Status:    "passing",
				},
			},
		}
		csns := structs.CheckServiceNodes{
			csn1,
			csn2,
			csn3,
			csn4,
		}
		dbOpts := structs.DiscoveryTargetOpts{
			Service:    dbUID.Name,
			Namespace:  dbUID.NamespaceOrDefault(),
			Partition:  dbUID.PartitionOrDefault(),
			Datacenter: "dc1",
		}
		dbChainID := structs.ChainID(dbOpts)

		events = append(events,
			UpdateEvent{
				CorrelationID: "upstream-target:" + dbChainID + ":" + dbUID.String(),
				Result: &structs.IndexedCheckServiceNodes{
					Nodes: csns,
				},
			},
		)

	default:
		t.Fatalf("unexpected variation: %q", variation)
	}

	return events
}
