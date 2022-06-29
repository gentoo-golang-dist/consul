//go:build consulent
// +build consulent

package state

import (
	"net"
	"testing"

	"github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/types"
)

// TODO: ensure all of the "all of these indexes should have been set" assertions below are complete

func testIndexerTableChecks() map[string]indexerTestCase {
	obj := &structs.HealthCheck{
		Node:           "NoDe",
		ServiceID:      "SeRvIcE",
		ServiceName:    "ServiceName",
		CheckID:        "CheckID",
		Status:         "PASSING",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}
	objWPeer := &structs.HealthCheck{
		Node:           "NoDe",
		ServiceID:      "SeRvIcE",
		ServiceName:    "ServiceName",
		CheckID:        "CheckID",
		Status:         "PASSING",
		PeerName:       "Peer1",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: NodeCheckQuery{
					Node:           "NoDe",
					CheckID:        "CheckId",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00node\x00checkid\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00ns1\x00node\x00checkid\x00"),
			},
			prefix: []indexValue{
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00internal\x00ns1\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: pbnamespace.WildcardName},
					expected: []byte("ap1\x00internal\x00"),
				},
				{
					source: Query{
						Value:          "nOdE",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00ns1\x00node\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: NodeCheckQuery{
							Node:           "NoDe",
							CheckID:        "CheckId",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00node\x00checkid\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00ns1\x00node\x00checkid\x00"),
					},
					prefix: []indexValue{
						{
							source: Query{
								Value:          "nOdE",
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: []byte("ap1\x00peer1\x00ns1\x00node\x00"),
						},
					},
				},
			},
		},
		indexStatus: {
			read: indexValue{
				source: Query{
					Value:          "PASSING",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00passing\x00"),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					[]byte("ap1\x00internal\x00ns1\x00passing\x00"),
					[]byte("ap1\x00internal\x00*\x00passing\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "PASSING",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00passing\x00"),
					},
					writeMulti: indexValueMulti{
						source: objWPeer,
						expected: [][]byte{
							[]byte("ap1\x00peer1\x00ns1\x00passing\x00"),
							[]byte("ap1\x00peer1\x00*\x00passing\x00"),
						},
					},
				},
			},
		},
		indexService: {
			read: indexValue{
				source: Query{
					Value:          "ServiceName",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00servicename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00ns1\x00servicename\x00"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "ServiceName",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00servicename\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00ns1\x00servicename\x00"),
					},
				},
			},
		},
		indexNodeService: {
			read: indexValue{
				source: NodeServiceQuery{
					Node:           "NoDe",
					Service:        "SeRvIcE",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00node\x00service\x00"),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					[]byte("ap1\x00internal\x00ns1\x00node\x00service\x00"),
					[]byte("ap1\x00internal\x00*\x00node\x00service\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: NodeServiceQuery{
							Node:           "NoDe",
							PeerName:       "Peer1",
							Service:        "SeRvIcE",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00node\x00service\x00"),
					},
					writeMulti: indexValueMulti{
						source: objWPeer,
						expected: [][]byte{
							[]byte("ap1\x00peer1\x00ns1\x00node\x00service\x00"),
							[]byte("ap1\x00peer1\x00*\x00node\x00service\x00"),
						},
					},
				},
			},
		},
		indexNode: {
			read: indexValue{
				source: Query{
					Value:          "NoDe",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00node\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00node\x00"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "NoDe",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00peer1\x00node\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00node\x00"),
					},
				},
			},
		},
	}
}

func testIndexerTableMeshTopology() map[string]indexerTestCase {
	obj := upstreamDownstream{
		Upstream: structs.ServiceName{
			Name:           "UpStReAm",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		},
		Downstream: structs.ServiceName{
			Name:           "DownStream",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
		},
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: []interface{}{
					structs.ServiceName{
						Name:           "UpStReAm",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					structs.ServiceName{
						Name:           "DownStream",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
					},
				},
				expected: []byte("ap1/ns1/upstream\x00ap2/ns2/downstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/upstream\x00ap2/ns2/downstream\x00"),
			},
		},
		indexUpstream: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "UpStReAm",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1/ns1/upstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/upstream\x00"),
			},
		},
		indexDownstream: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "DownStream",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
				},
				expected: []byte("ap2/ns2/downstream\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap2/ns2/downstream\x00"),
			},
		},
	}
}

func testIndexerTableGatewayServices() map[string]indexerTestCase {
	obj := &structs.GatewayService{
		Gateway: structs.ServiceName{
			Name:           "GateWay",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		},
		Service: structs.ServiceName{
			Name:           "SerVice",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
		},
		Port: 50123,
	}
	encodedPort := string([]byte{0x96, 0x8f, 0x06, 0, 0, 0, 0, 0, 0, 0})
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: []interface{}{
					structs.ServiceName{
						Name:           "GateWay",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					structs.ServiceName{
						Name:           "SerVice",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
					},
					50123,
				},
				expected: []byte("ap1/ns1/gateway\x00ap2/ns2/service\x00" + encodedPort),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/gateway\x00ap2/ns2/service\x00" + encodedPort),
			},
		},
		indexGateway: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "GateWay",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1/ns1/gateway\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1/ns1/gateway\x00"),
			},
		},
		indexService: {
			read: indexValue{
				source: structs.ServiceName{
					Name:           "SerVice",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap2", Namespace: "Ns2"},
				},
				expected: []byte("ap2/ns2/service\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap2/ns2/service\x00"),
			},
		},
	}
}

func testIndexerTableNodes() map[string]indexerTestCase {
	uuidBuf, uuid := generateUUID()

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: Query{
					Value:          "NoDeId",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
				},
				expected: []byte("ap1\x00internal\x00nodeid\x00"),
			},
			write: indexValue{
				source: &structs.Node{
					Node:      "NoDeId",
					Partition: "Ap1",
				},
				expected: []byte("ap1\x00internal\x00nodeid\x00"),
			},
			prefix: []indexValue{
				{
					source:   (*acl.EnterpriseMeta)(nil),
					expected: []byte("default\x00internal\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00internal\x00"),
				},
				{
					source: Query{
						Value:          "NoDeId",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00nodeid\x00"),
				},
				{
					source: Query{
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "NoDeId",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
						},
						expected: []byte("ap1\x00peer1\x00nodeid\x00"),
					},
					write: indexValue{
						source: &structs.Node{
							Node:      "NoDeId",
							PeerName:  "Peer1",
							Partition: "Ap1",
						},
						expected: []byte("ap1\x00peer1\x00nodeid\x00"),
					},
					prefix: []indexValue{
						{
							source: Query{
								Value:          "NoDeId",
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: []byte("ap1\x00peer1\x00nodeid\x00"),
						},
						{
							source: Query{
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: []byte("ap1\x00peer1\x00"),
						},
					},
				},
			},
		},
		indexUUID: {
			read: indexValue{
				source: Query{
					Value:          uuid,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
				},
				expected: append([]byte("ap1\x00internal\x00"), uuidBuf...),
			},
			write: indexValue{
				source: &structs.Node{
					ID:        types.NodeID(uuid),
					Node:      "NoDeId",
					Partition: "Ap1",
				},
				expected: append([]byte("ap1\x00internal\x00"), uuidBuf...),
			},
			prefix: []indexValue{
				{
					source:   (*acl.EnterpriseMeta)(nil),
					expected: []byte("default\x00internal\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00internal\x00"),
				},
				{
					source: Query{
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00"),
				},
				{ // partial length
					source: Query{
						Value:          uuid[:6],
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: append([]byte("ap1\x00internal\x00"), uuidBuf[:3]...),
				},
				{ // full length
					source: Query{
						Value:          uuid,
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: append([]byte("ap1\x00internal\x00"), uuidBuf...),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          uuid,
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
						},
						expected: append([]byte("ap1\x00peer1\x00"), uuidBuf...),
					},
					write: indexValue{
						source: &structs.Node{
							ID:        types.NodeID(uuid),
							Node:      "NoDeId",
							Partition: "Ap1",
							PeerName:  "Peer1",
						},
						expected: append([]byte("ap1\x00peer1\x00"), uuidBuf...),
					},
					prefix: []indexValue{
						{ // partial length
							source: Query{
								Value:          uuid[:6],
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: append([]byte("ap1\x00peer1\x00"), uuidBuf[:3]...),
						},
						{ // full length
							source: Query{
								Value:          uuid,
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: append([]byte("ap1\x00peer1\x00"), uuidBuf...),
						},
						{
							source: Query{
								PeerName:       "Peer1",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
							expected: []byte("ap1\x00peer1\x00"),
						},
					},
				},
			},
		},
		indexMeta: {
			read: indexValue{
				source: KeyValueQuery{
					Key:            "KeY",
					Value:          "VaLuE",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
				},
				expected: []byte("ap1\x00internal\x00KeY\x00VaLuE\x00"),
			},
			writeMulti: indexValueMulti{
				source: &structs.Node{
					Node:      "NoDeId",
					Partition: "Ap1",
					Meta: map[string]string{
						"MaP-kEy-1": "mAp-VaL-1",
						"mAp-KeY-2": "MaP-vAl-2",
					},
				},
				expected: [][]byte{
					[]byte("ap1\x00internal\x00MaP-kEy-1\x00mAp-VaL-1\x00"),
					[]byte("ap1\x00internal\x00mAp-KeY-2\x00MaP-vAl-2\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: KeyValueQuery{
							Key:            "KeY",
							Value:          "VaLuE",
							PeerName:       "Peer1",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
						},
						expected: []byte("ap1\x00peer1\x00KeY\x00VaLuE\x00"),
					},
					writeMulti: indexValueMulti{
						source: &structs.Node{
							Node:      "NoDeId",
							Partition: "Ap1",
							PeerName:  "Peer1",
							Meta: map[string]string{
								"MaP-kEy-1": "mAp-VaL-1",
								"mAp-KeY-2": "MaP-vAl-2",
							},
						},
						expected: [][]byte{
							[]byte("ap1\x00peer1\x00MaP-kEy-1\x00mAp-VaL-1\x00"),
							[]byte("ap1\x00peer1\x00mAp-KeY-2\x00MaP-vAl-2\x00"),
						},
					},
				},
			},
		},

		// TODO(partitions): fix schema tests for tables that reference nodes too
	}
}

func testIndexerTableServices() map[string]indexerTestCase {
	obj := &structs.ServiceNode{
		Node:           "NoDeId",
		ServiceID:      "SeRviCe",
		ServiceName:    "ServiceName",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
	}
	objWPeer := &structs.ServiceNode{
		Node:           "NoDeId",
		ServiceID:      "SeRviCe",
		ServiceName:    "ServiceName",
		EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		PeerName:       "Peer1",
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: NodeServiceQuery{
					Node:           "NoDeId",
					Service:        "SeRvIcE",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00nodeid\x00service\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00ns1\x00nodeid\x00service\x00"),
			},
			prefix: []indexValue{
				{
					source:   (*acl.EnterpriseMeta)(nil),
					expected: []byte("default\x00internal\x00default\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: pbnamespace.WildcardName},
					expected: []byte("ap1\x00internal\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00internal\x00ns1\x00"),
				},
				{
					source: Query{
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00ns1\x00"),
				},
				{
					source: Query{
						Value:          "NoDeId",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00internal\x00ns1\x00nodeid\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: NodeServiceQuery{
							Node:           "NoDeId",
							Service:        "SeRvIcE",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00nodeid\x00service\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00ns1\x00nodeid\x00service\x00"),
					},
					prefix: []indexValue{
						{
							source: Query{
								Value:          "NoDeId",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
								PeerName:       "Peer1",
							},
							expected: []byte("ap1\x00peer1\x00ns1\x00nodeid\x00"),
						},
						{
							source: Query{
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
								PeerName:       "Peer1",
							},
							expected: []byte("ap1\x00peer1\x00ns1\x00"),
						},
					},
				},
			},
		},
		indexNode: {
			read: indexValue{
				source: Query{
					Value:          "NoDeId",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00nodeid\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00nodeid\x00"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "NoDeId",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00nodeid\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00nodeid\x00"),
					},
				},
			},
		},
		indexService: {
			read: indexValue{
				source: Query{
					Value:          "ServiceName",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00servicename\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00ns1\x00servicename\x00"),
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: Query{
							Value:          "ServiceName",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00servicename\x00"),
					},
					write: indexValue{
						source:   objWPeer,
						expected: []byte("ap1\x00peer1\x00ns1\x00servicename\x00"),
					},
				},
			},
		},
		indexConnect: {
			read: indexValue{
				source: Query{
					Value:          "ConnectName",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00connectname\x00"),
			},
			write: indexValue{
				source: &structs.ServiceNode{
					ServiceName:    "ConnectName",
					ServiceConnect: structs.ServiceConnect{Native: true},
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00connectname\x00"),
			},
			extra: []indexerTestCase{
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName: "ServiceName",
							ServiceKind: structs.ServiceKindConnectProxy,
							ServiceProxy: structs.ConnectProxyConfig{
								DestinationServiceName: "ConnectName",
							},
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: []byte("ap1\x00internal\x00ns1\x00connectname\x00"),
					},
				},
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName: "ServiceName",
							ServiceKind: structs.ServiceKindConnectProxy,
							ServiceProxy: structs.ConnectProxyConfig{
								DestinationServiceName: "ConnectName",
							},
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00connectname\x00"),
					},
				},
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							EnterpriseMeta: acl.EnterpriseMeta{Namespace: "Ns1"},
						},
						expectedIndexMissing: true,
					},
				},
				{
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							ServiceKind:    structs.ServiceKindTerminatingGateway,
							EnterpriseMeta: acl.EnterpriseMeta{Namespace: "Ns1"},
						},
						expectedIndexMissing: true,
					},
				},
				{
					read: indexValue{
						source: Query{
							Value:          "ConnectName",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00connectname\x00"),
					},
					write: indexValue{
						source: &structs.ServiceNode{
							ServiceName:    "ConnectName",
							ServiceConnect: structs.ServiceConnect{Native: true},
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00connectname\x00"),
					},
				},
			},
		},
		indexKind: {
			read: indexValue{
				source: Query{
					Value:          "connect-proxy",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00connect-proxy\x00"),
			},
			writeMulti: indexValueMulti{
				source: &structs.ServiceNode{
					ServiceKind:    structs.ServiceKindConnectProxy,
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
				},
				expected: [][]byte{
					[]byte("ap1\x00internal\x00ns1\x00connect-proxy\x00"),
					[]byte("ap1\x00internal\x00*\x00connect-proxy\x00"),
				},
			},
			extra: []indexerTestCase{
				{
					writeMulti: indexValueMulti{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							ServiceKind:    structs.ServiceKindTypical,
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						},
						expected: [][]byte{
							[]byte("ap1\x00internal\x00ns1\x00\x00"),
							[]byte("ap1\x00internal\x00*\x00\x00"),
						},
					},
				},
				{
					writeMulti: indexValueMulti{
						source: &structs.ServiceNode{
							ServiceName:    "ServiceName",
							ServiceKind:    structs.ServiceKindTypical,
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: [][]byte{
							[]byte("ap1\x00peer1\x00ns1\x00\x00"),
							[]byte("ap1\x00peer1\x00*\x00\x00"),
						},
					},
				},
				{
					read: indexValue{
						source: Query{
							Value:          "connect-proxy",
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: []byte("ap1\x00peer1\x00ns1\x00connect-proxy\x00"),
					},
					writeMulti: indexValueMulti{
						source: &structs.ServiceNode{
							ServiceKind:    structs.ServiceKindConnectProxy,
							EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							PeerName:       "Peer1",
						},
						expected: [][]byte{
							[]byte("ap1\x00peer1\x00ns1\x00connect-proxy\x00"),
							[]byte("ap1\x00peer1\x00*\x00connect-proxy\x00"),
						},
					},
				},
			},
		},
	}
}

func testIndexerTableServiceVirtualIPs() map[string]indexerTestCase {
	obj := ServiceVirtualIP{
		Service: structs.PeeredServiceName{
			ServiceName: structs.ServiceName{
				Name:           "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
			},
		},
		IP: net.ParseIP("127.0.0.1"),
	}
	peeredObj := ServiceVirtualIP{
		Service: structs.PeeredServiceName{
			Peer: "Billing",
			ServiceName: structs.ServiceName{
				Name:           "foo",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
			},
		},
		IP: net.ParseIP("127.0.0.1"),
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: structs.PeeredServiceName{
					ServiceName: structs.ServiceName{
						Name:           "foo",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
				},
				expected: []byte("ap1\x00internal\x00ns1\x00foo\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00internal\x00ns1\x00foo\x00"),
			},
			prefix: []indexValue{
				{
					source: Query{
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "*"},
					},
					expected: []byte("ap1\x00internal\x00"),
				},
				{
					source: Query{
						Value:          "foo",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
						PeerName:       "*", // test wildcard PeerName
					},
					expected: []byte("ap1\x00peer:"),
				},
			},
			extra: []indexerTestCase{
				{
					read: indexValue{
						source: structs.PeeredServiceName{
							Peer: "Billing",
							ServiceName: structs.ServiceName{
								Name:           "foo",
								EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
							},
						},
						expected: []byte("ap1\x00peer:billing\x00ns1\x00foo\x00"),
					},
					write: indexValue{
						source:   peeredObj,
						expected: []byte("ap1\x00peer:billing\x00ns1\x00foo\x00"),
					},
				},
			},
		},
	}
}

func testIndexerTableKindServiceNames() map[string]indexerTestCase {
	obj := &KindServiceName{
		Service: structs.ServiceName{
			Name:           "web",
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
		},
		Kind: structs.ServiceKindTypical,
	}

	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: &KindServiceName{
					Service: structs.ServiceName{
						Name:           "web",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					Kind: structs.ServiceKindTypical,
				},
				expected: []byte("ap1\x00ns1\x00\x00web\x00"),
			},
			write: indexValue{
				source:   obj,
				expected: []byte("ap1\x00ns1\x00\x00web\x00"),
			},
		},
		indexKind: {
			read: indexValue{
				source: Query{
					Value:          string(structs.ServiceKindTypical),
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("Ap1", "Ns1"),
				},
				expected: []byte("ap1\x00ns1\x00\x00"),
			},
			writeMulti: indexValueMulti{
				source: obj,
				expected: [][]byte{
					[]byte("ap1\x00ns1\x00\x00"),
					[]byte("ap1\x00*\x00\x00"),
					[]byte("*\x00*\x00\x00"),
				},
			},
		},
	}
}

func TestStateStore_validateRegisterRequestTxn(t *testing.T) {
	maybeSkipEntTest(t)
	s := testStateStore(t)

	peerName := "my-peer"
	metaGood := acl.NewEnterpriseMetaWithPartition("my-ap", "my-ns")
	metaBadPartition := acl.NewEnterpriseMetaWithPartition("bad-ap", "my-ns")
	metaBadNamespace := acl.NewEnterpriseMetaWithPartition("my-ap", "bad-ns")

	require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "my-ap"}))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "my-ns", Partition: "my-ap"}, false))
	require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "the-node", Address: "127.0.0.1", Partition: "my-ap"}))
	require.NoError(t, s.EnsureService(4, "the-node", &structs.NodeService{Service: "api", ID: "api-1", EnterpriseMeta: metaGood}))

	type testCase struct {
		name      string
		input     structs.RegisterRequest
		expectErr string
	}

	run := func(t *testing.T, tc testCase) {
		txn := s.db.ReadTxn()
		defer txn.Abort()

		_, err := validateRegisterRequestTxn(txn, &tc.input, false)
		if tc.expectErr != "" {
			testutil.RequireErrorContains(t, err, tc.expectErr)
		} else {
			require.NoError(t, err)
		}
	}

	tt := []testCase{
		{
			name: "local node to non-existent partition",
			input: structs.RegisterRequest{
				Node:           "the-node",
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaBadPartition.PartitionOrDefault()),
			},
			expectErr: "cannot insert node into invalid partition",
		},
		{
			name: "local service to non-existent partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaBadPartition,
				},
			},
			expectErr: "cannot insert service into invalid partition",
		},
		{
			name: "local service to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaBadNamespace,
				},
			},
			expectErr: `Namespace "bad-ns" does not exist in Partition "my-ap"`,
		},
		{
			name: "local service to existing namespace and partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaGood,
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
		},
		{
			name: "mesh gateway to non-default namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Kind:           structs.ServiceKindMeshGateway,
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaGood,
				},
			},
			expectErr: `Services with kind "mesh-gateway" can only be registered in the "default" namespace`,
		},
		{
			name: "imported service to non-existent partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaBadPartition,
					PeerName:       peerName,
				},
				PeerName: peerName,
			},
			expectErr: "cannot insert service into invalid partition",
		},
		{
			name: "imported service to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: metaBadNamespace,
					PeerName:       peerName,
				},
				PeerName:       peerName,
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaBadNamespace.PartitionOrDefault()),
			},
		},
		{
			name: "local check to non-existent partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "chk1",
					EnterpriseMeta: metaBadPartition,
				},
			},
			expectErr: "cannot insert check into invalid partition",
		},
		{
			name: "local check to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "chk1",
					EnterpriseMeta: metaBadNamespace,
				},
			},
			expectErr: `Namespace "bad-ns" does not exist in Partition "my-ap"`,
		},
		{
			name: "imported check to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "api-check",
					ServiceName:    "api",
					PeerName:       peerName,
					EnterpriseMeta: metaBadNamespace,
				},
				PeerName:       peerName,
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaBadNamespace.PartitionOrDefault()),
			},
		},
		{
			name: "local node check outside of default namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "node-check",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(metaGood.PartitionOrDefault(), "my-ns"),
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
			expectErr: `Node level checks cannot exist outside of the default namespace`,
		},
		{
			name: "local node check to default namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "node-check",
					EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(metaGood.PartitionOrDefault(), acl.DefaultNamespaceName),
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
		},
		{
			name: "local service check to existing namespace and partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "api-check",
					ServiceID:      "api-1",
					EnterpriseMeta: metaGood,
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
		},
		{
			name: "local checks to non-existent partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "chk1",
						EnterpriseMeta: metaBadPartition,
					},
				},
			},
			expectErr: "cannot insert check into invalid partition",
		},
		{
			name: "local checks to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "chk1",
						EnterpriseMeta: metaBadNamespace,
					},
				},
			},
			expectErr: `Namespace "bad-ns" does not exist in Partition "my-ap"`,
		},
		{
			name: "imported checks to non-existent namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "api-check",
						ServiceName:    "api",
						PeerName:       peerName,
						EnterpriseMeta: metaBadNamespace,
					},
				},
				PeerName:       peerName,
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaBadNamespace.PartitionOrDefault()),
			},
		},
		{
			name: "local node checks outside of default namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "node-check",
						EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(metaGood.PartitionOrDefault(), "my-ns"),
					},
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
			expectErr: `Node level checks cannot exist outside of the default namespace`,
		},
		{
			name: "local node checks to default namespace",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "node-check",
						EnterpriseMeta: acl.NewEnterpriseMetaWithPartition(metaGood.PartitionOrDefault(), acl.DefaultNamespaceName),
					},
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
		},
		{
			name: "local service checks to existing namespace and partition",
			input: structs.RegisterRequest{
				Node: "the-node",
				Checks: structs.HealthChecks{
					{
						Node:           "the-node",
						CheckID:        "api-check",
						ServiceID:      "api-1",
						EnterpriseMeta: metaGood,
					},
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
		},
		{
			name: "service and node into different partitions",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
			expectErr: `Cannot register services and checks for multiple partitions in one registration request`,
		},
		{
			name: "service and check into different partitions",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
				},
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "api-check",
					ServiceID:      "api-1",
					EnterpriseMeta: metaGood,
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
			expectErr: `Cannot register services and checks for multiple partitions in one registration request`,
		},
		{
			name: "service and check into different namespaces",
			input: structs.RegisterRequest{
				Node: "the-node",
				Service: &structs.NodeService{
					Service:        "db",
					ID:             "db-1",
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: acl.DefaultNamespaceName},
				},
				Check: &structs.HealthCheck{
					Node:           "the-node",
					CheckID:        "api-check",
					ServiceID:      "api-1",
					EnterpriseMeta: metaGood,
				},
				EnterpriseMeta: *structs.NodeEnterpriseMetaInPartition(metaGood.PartitionOrDefault()),
			},
			expectErr: `Cannot register services and checks for multiple namespaces in one registration request`,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			run(t, tc)
		})
	}
}

func TestStateStore_Enterprise_GetNode(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))

	// initially does not exist in any partition
	for _, partition := range []string{pbpartition.DefaultName, "gamma"} {
		idx, out, err := s.GetNode("node1", structs.NodeEnterpriseMetaInPartition(partition), "")
		require.NoError(t, err)
		require.Nil(t, out)
		require.Equal(t, uint64(0), idx)
	}

	// Create it
	testRegisterNodeWithPartition(t, s, 3, "node1", "gamma")

	gammaEntMeta := structs.NodeEnterpriseMetaInPartition("gamma")

	// does not exist in the default partition
	idx, out, err := s.GetNode("node1", nil, "")
	require.NoError(t, err)
	require.Nil(t, out)
	require.Equal(t, uint64(0), idx)

	// exists in the gamma partition
	idx, out, err = s.GetNode("node1", gammaEntMeta, "")
	require.NoError(t, err)
	require.NotNil(t, out)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, "gamma", out.Partition)
	require.Equal(t, "node1", out.Node)

	// Case insensitive lookup should work as well
	idx, out, err = s.GetNode("NoDe1", gammaEntMeta, "")
	require.NoError(t, err)
	require.NotNil(t, out)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, "gamma", out.Partition)
	require.Equal(t, "node1", out.Node)
}

func TestStateStore_Enterprise_Nodes(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))

	// initially does not exist in any partition
	for _, partition := range []string{pbpartition.DefaultName, "gamma"} {
		idx, out, err := s.GetNode("node1", structs.NodeEnterpriseMetaInPartition(partition), "")
		require.NoError(t, err)
		require.Nil(t, out)
		require.Equal(t, uint64(0), idx)
	}

	// Create it
	testRegisterNodeWithPartition(t, s, 3, "node1", "gamma")

	gammaEntMeta := structs.NodeEnterpriseMetaInPartition("gamma")

	// does not exist in the default partition
	idx, nodes, err := s.Nodes(nil, nil, "")
	require.NoError(t, err)
	require.Empty(t, nodes)
	require.Equal(t, uint64(0), idx)

	// exists in the gamma partition
	idx, nodes, err = s.Nodes(nil, gammaEntMeta, "")
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	require.Equal(t, uint64(3), idx)
	require.Equal(t, "gamma", nodes[0].Partition)
	require.Equal(t, "node1", nodes[0].Node)
}

func TestStateStore_Enterprise_ensureNoNodeWithSimilarNameTxn(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
	require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "beta"}))

	gammaEntMeta := structs.NodeEnterpriseMetaInPartition("gamma")

	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:              nodeID,
		Node:            "node1",
		Address:         "1.2.3.4",
		TaggedAddresses: map[string]string{"hello": "world"},
		NodeMeta:        map[string]string{"somekey": "somevalue"},
		Check: &structs.HealthCheck{
			Node:    "node1",
			CheckID: structs.SerfCheckID,
			Status:  api.HealthPassing,
		},
		EnterpriseMeta: *gammaEntMeta,
	}
	require.NoError(t, s.EnsureRegistration(1, req))

	req = &structs.RegisterRequest{
		ID:      types.NodeID(""),
		Node:    "node2",
		Address: "10.0.0.1",
		Check: &structs.HealthCheck{
			Node:    "node2",
			CheckID: structs.SerfCheckID,
			Status:  api.HealthPassing,
		},
		EnterpriseMeta: *gammaEntMeta,
	}
	require.NoError(t, s.EnsureRegistration(2, req))

	tx := s.db.WriteTxnRestore()
	defer tx.Abort()

	node := &structs.Node{
		ID:        makeRandomNodeID(t),
		Node:      "NOdE1", // Name is similar but case is different
		Address:   "2.3.4.5",
		Partition: "gamma",
	}

	testutil.RunStep(t, "Lets conflict with node1 (has an ID)", func(t *testing.T) {
		require.Error(t, ensureNoNodeWithSimilarNameTxn(tx, node, false),
			"Should return an error since another name with similar name exists")
		require.Error(t, ensureNoNodeWithSimilarNameTxn(tx, node, true),
			"Should return an error since another name with similar name exists")
	})

	node.Node = "NoDe2"

	testutil.RunStep(t, "Lets conflict with node without ID", func(t *testing.T) {
		require.Error(t, ensureNoNodeWithSimilarNameTxn(tx, node, false),
			"Should return an error since another name with similar name exists")
		require.NoError(t, ensureNoNodeWithSimilarNameTxn(tx, node, true),
			"Should not clash with another similar node name without ID")
	})

	testutil.RunStep(t, "Set node1's Serf health to failing and replace it", func(t *testing.T) {
		// Set node1's Serf health to failing and replace it.
		newNode := &structs.Node{
			ID:        makeRandomNodeID(t),
			Node:      "node1",
			Address:   "2.3.4.5",
			Partition: "gamma",
		}
		require.Error(t, ensureNoNodeWithSimilarNameTxn(tx, newNode, false),
			"Should return an error since the previous node is still healthy")

		require.NoError(t, s.ensureCheckTxn(tx, 5, false, &structs.HealthCheck{
			Node:           "node1",
			CheckID:        structs.SerfCheckID,
			Status:         api.HealthCritical,
			EnterpriseMeta: *gammaEntMeta,
		}))
		require.NoError(t, ensureNoNodeWithSimilarNameTxn(tx, newNode, false))
	})

	testutil.RunStep(t, "nodes with the same name can coexist in different partitions", func(t *testing.T) {
		node := &structs.Node{
			ID:        makeRandomNodeID(t),
			Node:      "NOdE1", // Name is similar but case is different
			Address:   "2.3.4.5",
			Partition: "beta",
		}

		require.NoError(t, ensureNoNodeWithSimilarNameTxn(tx, node, false))
		require.NoError(t, ensureNoNodeWithSimilarNameTxn(tx, node, true))
	})
}

func TestStateStore_Enterprise_Catalog_ValidateRegisterRequest(t *testing.T) {
	maybeSkipEntTest(t)

	t.Parallel()

	type testcase struct {
		setupFn func(t *testing.T, s *Store)

		requestMeta          *acl.EnterpriseMeta
		serviceMeta          *acl.EnterpriseMeta
		serviceIsMeshGateway bool
		nodeCheckMeta        *acl.EnterpriseMeta
		serviceCheckMeta     *acl.EnterpriseMeta
		serviceChecksMeta    *acl.EnterpriseMeta

		expectMeta              *acl.EnterpriseMeta
		expectErr               string
		expectRequestMeta       *acl.EnterpriseMeta
		expectServiceMeta       *acl.EnterpriseMeta
		expectNodeCheckMeta     *acl.EnterpriseMeta
		expectServiceCheckMeta  *acl.EnterpriseMeta
		expectServiceChecksMeta *acl.EnterpriseMeta
	}

	cases := map[string]testcase{
		// ================== INVALID PARTITION ===================
		"node-invalid-partition": {
			requestMeta: &acl.EnterpriseMeta{Partition: "foo"},
			expectErr:   `Partition "foo" does not exist`,
		},
		"service-invalid-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta: &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:   `Partition "bar" does not exist`,
		},
		"node-check-invalid-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:   &acl.EnterpriseMeta{Partition: "foo"},
			nodeCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:     `Partition "bar" does not exist`,
		},
		"service-check-invalid-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:      &acl.EnterpriseMeta{Partition: "foo"},
			serviceCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:        `Partition "bar" does not exist`,
		},
		"service-checks-invalid-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceChecksMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:         `Partition "bar" does not exist`,
		},

		// ================== MIXED PARTITIONS ===================
		"node-and-service-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta: &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:   `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"node-and-node-check-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:   &acl.EnterpriseMeta{Partition: "foo"},
			nodeCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:     `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"node-and-service-check-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:      &acl.EnterpriseMeta{Partition: "foo"},
			serviceCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:        `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"node-and-service-checks-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceChecksMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:         `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"service-and-node-check-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:   &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta:   &acl.EnterpriseMeta{Partition: "foo"},
			nodeCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:     `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"service-and-service-check-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:      &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta:      &acl.EnterpriseMeta{Partition: "foo"},
			serviceCheckMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:        `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"service-and-service-checks-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceChecksMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:         `Cannot register services and checks for multiple partitions in one registration request`,
		},
		"service-checks-mixed-partitions": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceCheckMeta:  &acl.EnterpriseMeta{Partition: "foo"},
			serviceChecksMeta: &acl.EnterpriseMeta{Partition: "bar"},
			expectErr:         `Cannot register services and checks for multiple partitions in one registration request`,
		},

		// ================== INVALID NAMESPACE ===================
		"node-invalid-namespace-doesnt-matter": {
			requestMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:        &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"service-invalid-namespace": {
			requestMeta: &acl.EnterpriseMeta{Namespace: "default"},
			serviceMeta: &acl.EnterpriseMeta{Namespace: "foo"},
			expectErr:   `Namespace "foo" does not exist`,
		},
		"node-check-invalid-wrong-namespace": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:   &acl.EnterpriseMeta{Namespace: "default"},
			nodeCheckMeta: &acl.EnterpriseMeta{Namespace: "foo"},
			expectErr:     `Node level checks cannot exist outside of the default namespace`,
		},
		"service-check-invalid-namespace": {
			requestMeta:      &acl.EnterpriseMeta{Namespace: "default"},
			serviceCheckMeta: &acl.EnterpriseMeta{Namespace: "bar"},
			expectErr:        `Namespace "bar" does not exist`,
		},
		"service-checks-invalid-namespace": {
			requestMeta:       &acl.EnterpriseMeta{Namespace: "default"},
			serviceChecksMeta: &acl.EnterpriseMeta{Namespace: "bar"},
			expectErr:         `Namespace "bar" does not exist`,
		},

		// ================== PARTITION PRECEDENCE ===================
		// NOTE: not relevant for node, since it always wins
		"service-partition-precedence": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{},
			expectMeta:        &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectServiceMeta: &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
		},
		"node-check-partition-precedence": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:         &acl.EnterpriseMeta{Partition: "foo"},
			nodeCheckMeta:       &acl.EnterpriseMeta{},
			expectMeta:          &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectRequestMeta:   &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectNodeCheckMeta: &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
		},
		"service-check-partition-precedence": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:            &acl.EnterpriseMeta{Partition: "foo"},
			serviceCheckMeta:       &acl.EnterpriseMeta{},
			expectMeta:             &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectRequestMeta:      &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectServiceCheckMeta: &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
		},
		"service-checks-partition-precedence": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
			},
			requestMeta:             &acl.EnterpriseMeta{Partition: "foo"},
			serviceChecksMeta:       &acl.EnterpriseMeta{},
			expectMeta:              &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectRequestMeta:       &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
			expectServiceChecksMeta: &acl.EnterpriseMeta{Partition: "foo", Namespace: "default"},
		},

		// ================== NAMESPACE PRECEDENCE ===================
		// NOTE: not relevant for node or node-check
		"service-ns-precedence-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Namespace: "default"},
			serviceMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:        &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectServiceMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-ns-precedence-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "some", Namespace: "default"},
			serviceMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:        &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "some", Namespace: "default"},
			expectServiceMeta: &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
		},
		"service-check-ns-precedence-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:            &acl.EnterpriseMeta{Namespace: "default"},
			serviceCheckMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:             &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta:      &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectServiceCheckMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-check-ns-precedence-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:            &acl.EnterpriseMeta{Namespace: "default", Partition: "some"},
			serviceCheckMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:             &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectRequestMeta:      &acl.EnterpriseMeta{Namespace: "default", Partition: "some"},
			expectServiceCheckMeta: &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
		},
		"service-checks-ns-precedence-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:             &acl.EnterpriseMeta{Namespace: "default"},
			serviceChecksMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:              &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta:       &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectServiceChecksMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-checks-ns-precedence-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:             &acl.EnterpriseMeta{Partition: "some", Namespace: "default"},
			serviceChecksMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:              &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
			expectRequestMeta:       &acl.EnterpriseMeta{Partition: "some", Namespace: "default"},
			expectServiceChecksMeta: &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
		},

		// ================== NAMESPACE DEFAULTED ===================
		// NOTE: not relevant for node or node-check
		"service-ns-defaulted-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{},
			expectMeta:        &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectServiceMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-ns-defaulted-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			serviceMeta:       &acl.EnterpriseMeta{},
			expectMeta:        &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectRequestMeta: &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectServiceMeta: &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
		},
		"service-check-ns-defaulted-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:            &acl.EnterpriseMeta{Namespace: "foo"},
			serviceCheckMeta:       &acl.EnterpriseMeta{},
			expectMeta:             &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta:      &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectServiceCheckMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-check-ns-defaulted-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:            &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			serviceCheckMeta:       &acl.EnterpriseMeta{},
			expectMeta:             &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectRequestMeta:      &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectServiceCheckMeta: &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
		},
		"service-checks-ns-defaulted-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:             &acl.EnterpriseMeta{Namespace: "foo"},
			serviceChecksMeta:       &acl.EnterpriseMeta{},
			expectMeta:              &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectRequestMeta:       &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
			expectServiceChecksMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "foo"},
		},
		"service-checks-ns-defaulted-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
			},
			requestMeta:             &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			serviceChecksMeta:       &acl.EnterpriseMeta{},
			expectMeta:              &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectRequestMeta:       &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
			expectServiceChecksMeta: &acl.EnterpriseMeta{Namespace: "foo", Partition: "some"},
		},
		// ================== MISC ===================
		"multi-ns-default-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{Namespace: "bar"},
			serviceChecksMeta: &acl.EnterpriseMeta{Namespace: "foo"},
			expectErr:         `Cannot register services and checks for multiple namespaces in one registration request`,
		},
		"multi-ns-some-partition": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "some"}))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "some"}, true))
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "some"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
			serviceMeta:       &acl.EnterpriseMeta{Partition: "some", Namespace: "bar"},
			serviceChecksMeta: &acl.EnterpriseMeta{Partition: "some", Namespace: "foo"},
			expectErr:         `Cannot register services and checks for multiple namespaces in one registration request`,
		},
		"node-register-default": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:       &acl.EnterpriseMeta{Namespace: "foo"},
			expectMeta:        &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectRequestMeta: &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"mesh-gateway-valid-in-default-namespace": {
			requestMeta:          &acl.EnterpriseMeta{},
			serviceMeta:          &acl.EnterpriseMeta{},
			serviceIsMeshGateway: true,
			expectMeta:           &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectRequestMeta:    &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
			expectServiceMeta:    &acl.EnterpriseMeta{Partition: "default", Namespace: "default"},
		},
		"mesh-gateway-invalid-in-non-default-namespace": {
			setupFn: func(t *testing.T, s *Store) {
				require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
			},
			requestMeta:          &acl.EnterpriseMeta{Namespace: "foo"},
			serviceMeta:          &acl.EnterpriseMeta{},
			serviceIsMeshGateway: true,
			expectErr:            `Services with kind "mesh-gateway" can only be registered in the "default" namespace`,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// t.Parallel()

			s := testStateStore(t)

			if tc.setupFn != nil {
				tc.setupFn(t, s)
			}

			nodeID := makeRandomNodeID(t)
			req := &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
			}
			if tc.requestMeta != nil {
				req.EnterpriseMeta = *tc.requestMeta
			}
			if tc.serviceMeta != nil {
				req.Service = &structs.NodeService{
					ID:             "redis1",
					Service:        "redis",
					Port:           8080,
					EnterpriseMeta: *tc.serviceMeta,
				}
				if tc.serviceIsMeshGateway {
					req.Service.Kind = structs.ServiceKindMeshGateway
				}
			}
			if tc.nodeCheckMeta != nil {
				req.Check = &structs.HealthCheck{
					Node:           "node1",
					CheckID:        "check1",
					Name:           "check1",
					EnterpriseMeta: *tc.nodeCheckMeta,
				}
				require.Nil(t, tc.serviceCheckMeta)
			}
			if tc.serviceCheckMeta != nil {
				req.Check = &structs.HealthCheck{
					Node:           "node1",
					CheckID:        "check1",
					Name:           "check1",
					ServiceID:      "web",
					ServiceName:    "web",
					EnterpriseMeta: *tc.serviceCheckMeta,
				}
			}
			if tc.serviceChecksMeta != nil {
				req.Checks = structs.HealthChecks{&structs.HealthCheck{
					Node:           "node1",
					CheckID:        "check1",
					Name:           "check1",
					ServiceID:      "web",
					ServiceName:    "web",
					EnterpriseMeta: *tc.serviceChecksMeta,
				}}
			}

			meta, err := s.ValidateRegisterRequest(req)
			if tc.expectErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErr)
				assert.Nil(t, meta)
			} else {
				require.NoError(t, err)
				assert.NotNil(t, meta)
				assert.Equal(t, tc.expectMeta, meta, "incorrect result meta")

				assert.Equal(t, tc.expectRequestMeta, &req.EnterpriseMeta, "incorrect request entmeta")
				if tc.serviceMeta != nil {
					assert.Equal(t, tc.expectServiceMeta, &req.Service.EnterpriseMeta, "incorrect service entmeta")
				}
				if tc.nodeCheckMeta != nil {
					assert.Equal(t, tc.expectNodeCheckMeta, &req.Check.EnterpriseMeta, "incorrect node check entmeta")
				}
				if tc.serviceCheckMeta != nil {
					assert.Equal(t, tc.expectServiceCheckMeta, &req.Check.EnterpriseMeta, "incorrect service check entmeta")
				}
				if tc.serviceChecksMeta != nil {
					assert.Equal(t, tc.expectServiceChecksMeta, &req.Checks[0].EnterpriseMeta, "incorrect service checks entmeta")
				}
			}
		})
	}
}

func TestStateStore_Enterprise_Catalog_EnsureRegistration(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	// Testing Strategy:
	//
	// Much of what happens during EnsureRegistration is shared with OSS code and thus the main tests
	// exist elsewhere. The tests in this function are specifically meant to test the enteprise
	// functionality ONLY.

	// Checking for the validity of a namespace is done with a call to validateRegisterRequestTxn.
	// The other conditions enforced in that function will not have specific tests here but
	// instead will be tested in another top level test. This test ensures that the other
	// is being called.
	t.Run("service-invalid-namespace", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		err := s.EnsureRegistration(9, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Namespace \"foo\" does not exist")
	})

	t.Run("service-invalid-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
			},
		}

		err := s.EnsureRegistration(9, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), "Partition \"foo\" does not exist")
	})

	t.Run("service-overwrite", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := func() *structs.RegisterRequest {
			return &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
				Service: &structs.NodeService{
					ID:             "redis1",
					Service:        "redis",
					Port:           8080,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
			}
		}

		require.NoError(t, s.EnsureRegistration(9, req()))

		// make sure we have it in the store
		validateService := func(t *testing.T) {
			t.Helper()
			idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.Equal(t, "foo", ns.Namespace)
			require.Equal(t, "redis", ns.Service)
			require.Equal(t, uint64(9), idx)
		}
		validateService(t)

		// register it again - no error
		require.NoError(t, s.EnsureRegistration(15, req()))

		// ensures the indexing has remained constant and therefore no insertion was done.
		// this means that looking up by
		validateService(t)
	})

	t.Run("service-overwrite-in-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))

		nodeID := makeRandomNodeID(t)
		req := func() *structs.RegisterRequest {
			return &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
				Service: &structs.NodeService{
					ID:             "redis1",
					Service:        "redis",
					Port:           8080,
					EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
				},
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
			}
		}

		require.NoError(t, s.EnsureRegistration(9, req()))

		// make sure we have it in the store
		validateService := func(t *testing.T) {
			t.Helper()
			idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)
			require.Equal(t, "gamma", ns.Partition)
			require.Equal(t, "foo", ns.Namespace)
			require.Equal(t, "redis", ns.Service)
			require.Equal(t, uint64(9), idx)
		}
		validateService(t)

		// register it again - no error
		require.NoError(t, s.EnsureRegistration(15, req()))

		// ensures the indexing has remained constant and therefore no insertion was done.
		// this means that looking up by
		validateService(t)
	})

	t.Run("service-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"services":                   9,
			"kind_service_names.typical": 9,

			// partition+peering specific
			"kind_service_names.partition.default:typical":         9,
			"partition.default:peer.internal:nodes":                9,
			"partition.default:peer.internal:node.node1":           9,
			"partition.default:peer.internal:services":             9,
			"partition.default:peer.internal:service_kind.typical": 9,

			// partition+peering+namespace
			"kind_service_names.partition.default:namespace.foo:typical":         9,
			"partition.default:peer.internal:namespace.foo:services":             9,
			"partition.default:peer.internal:namespace.foo:service.redis":        9,
			"partition.default:peer.internal:namespace.foo:service_kind.typical": 9,
		},
			"partition.default:namespace",
		)
	})

	t.Run("service-indexing-in-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "gamma", ns.Partition)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"services":                   9,
			"kind_service_names.typical": 9,

			// partition+peering
			"kind_service_names.partition.gamma:typical":         9,
			"partition.gamma:peer.internal:nodes":                9,
			"partition.gamma:peer.internal:node.node1":           9,
			"partition.gamma:peer.internal:services":             9,
			"partition.gamma:peer.internal:service_kind.typical": 9,

			// partition+peering+namespace
			"kind_service_names.partition.gamma:namespace.foo:typical":         9,
			"partition.gamma:peer.internal:namespace.foo:services":             9,
			"partition.gamma:peer.internal:namespace.foo:service.redis":        9,
			"partition.gamma:peer.internal:namespace.foo:service_kind.typical": 9,
		},
			"partition",
			"partition.gamma:namespace",
		)
	})

	t.Run("service-allow-dup-name-via-namespaces", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		req2 := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8081,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		}

		require.NoError(t, s.EnsureRegistration(10, req2))

		// make sure we have it in the store
		idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, 8080, ns.Port)
		require.Equal(t, "default", ns.Partition)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "bar"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, 8081, ns.Port)
		require.Equal(t, "default", ns.Partition)
		require.Equal(t, "bar", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(10), idx)
	})

	t.Run("service-allow-dup-name-via-partitions", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "foo"}))
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "bar"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "some", Partition: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "some", Partition: "bar"}, true))

		require.NoError(t, s.EnsureRegistration(9, &structs.RegisterRequest{
			ID:      makeRandomNodeID(t),
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "some"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
		}))
		{
			idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "foo", Namespace: "some"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)
			assert.Equal(t, 8080, ns.Port)
			assert.Equal(t, "foo", ns.Partition)
			assert.Equal(t, "some", ns.Namespace)
			assert.Equal(t, "redis", ns.Service)
			assert.Equal(t, uint64(9), idx)
		}

		require.NoError(t, s.EnsureRegistration(10, &structs.RegisterRequest{
			ID:      makeRandomNodeID(t),
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8081,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "some"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
		}))

		// make sure we have it in the store where we expect

		for _, entMeta := range []*acl.EnterpriseMeta{
			{},
			{Namespace: "some"},
			{Partition: "foo"},
		} {
			_, ns, err := s.NodeService(nil, "node1", "redis1", entMeta, "")
			require.NoError(t, err)
			require.Nil(t, ns)
		}

		{
			idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "foo", Namespace: "some"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)
			assert.Equal(t, 8080, ns.Port)
			assert.Equal(t, "foo", ns.Partition)
			assert.Equal(t, "some", ns.Namespace)
			assert.Equal(t, "redis", ns.Service)
			assert.Equal(t, uint64(9), idx)
		}

		{
			idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "bar", Namespace: "some"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)
			assert.Equal(t, 8081, ns.Port)
			assert.Equal(t, "bar", ns.Partition)
			assert.Equal(t, "some", ns.Namespace)
			assert.Equal(t, "redis", ns.Service)
			assert.Equal(t, uint64(10), idx)
		}
	})

	t.Run("check-register-missing-svc", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		svcReq := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "web",
				Service:        "web",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, svcReq))

		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		}

		// check is being registered in namespace bar but the service was registered in foo
		err := s.EnsureRegistration(10, req)
		require.Error(t, err)
		require.Contains(t, err.Error(), ErrMissingService.Error())
	})

	t.Run("check-register-update-svc-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		svcReq := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "web",
				Service:        "web",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, svcReq))

		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			SkipNodeUpdate: true,
		}

		err := s.EnsureRegistration(10, req)
		require.NoError(t, err)

		// Ensure the check was registered
		idx, check, err := s.NodeCheck("node1", "check", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set - but not updated by the check registration
		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"services":                   9,
			"checks":                     10,
			"kind_service_names.typical": 9,

			// partition+peering
			"kind_service_names.partition.default:typical":         9,
			"partition.default:peer.internal:checks":               10,
			"partition.default:peer.internal:nodes":                9,
			"partition.default:peer.internal:node.node1":           9,
			"partition.default:peer.internal:services":             9,
			"partition.default:peer.internal:service_kind.typical": 10,

			// partition+peering+namespace
			"kind_service_names.partition.default:namespace.foo:typical":         9,
			"partition.default:peer.internal:namespace.foo:checks":               10,
			"partition.default:peer.internal:namespace.foo:services":             9,
			"partition.default:peer.internal:namespace.foo:service.web":          10,
			"partition.default:peer.internal:namespace.foo:service_kind.typical": 10,
		},
			"partition.default:namespace",
		)
		tx.Abort()

		req2 := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			SkipNodeUpdate: true,
		}

		err = s.EnsureRegistration(11, req2)
		require.NoError(t, err)

		tx = s.db.Txn(false)
		defer tx.Abort()

		// Ensure the check was registered
		idx, check, err = s.NodeCheck("node1", "check", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"services":                   9,
			"checks":                     10,
			"kind_service_names.typical": 9,

			// partition+peering specific
			"kind_service_names.partition.default:typical":         9,
			"partition.default:peer.internal:checks":               10,
			"partition.default:peer.internal:nodes":                9,
			"partition.default:peer.internal:node.node1":           9,
			"partition.default:peer.internal:service_kind.typical": 10,
			"partition.default:peer.internal:services":             9,

			// partition+peering+namespace
			"kind_service_names.partition.default:namespace.foo:typical":         9,
			"partition.default:peer.internal:namespace.foo:checks":               10,
			"partition.default:peer.internal:namespace.foo:services":             9,
			"partition.default:peer.internal:namespace.foo:service.web":          10,
			"partition.default:peer.internal:namespace.foo:service_kind.typical": 10,
		},
			"partition.default:namespace",
		)
	})

	t.Run("check-register-update-svc-indexing-in-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "gamma"}, true))

		nodeID := makeRandomNodeID(t)
		svcReq := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "web",
				Service:        "web",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
		}

		require.NoError(t, s.EnsureRegistration(9, svcReq))

		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
			SkipNodeUpdate: true,
		}

		err := s.EnsureRegistration(10, req)
		require.NoError(t, err)

		// Ensure the check was registered
		idx, check, err := s.NodeCheck("node1", "check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set - but not updated by the check registration
		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"checks":                     10,
			"services":                   9,
			"kind_service_names.typical": 9,

			// partition+peering
			"kind_service_names.partition.gamma:typical":         9,
			"partition.gamma:peer.internal:checks":               10,
			"partition.gamma:peer.internal:nodes":                9,
			"partition.gamma:peer.internal:node.node1":           9,
			"partition.gamma:peer.internal:services":             9,
			"partition.gamma:peer.internal:service_kind.typical": 10,

			// partition+peering+namespace
			"kind_service_names.partition.gamma:namespace.foo:typical":         9,
			"partition.gamma:peer.internal:namespace.foo:checks":               10,
			"partition.gamma:peer.internal:namespace.foo:services":             9,
			"partition.gamma:peer.internal:namespace.foo:service.web":          10,
			"partition.gamma:peer.internal:namespace.foo:service_kind.typical": 10,
		},
			"partition",
			"partition.gamma:namespace",
		)
		tx.Abort()

		req2 := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "check",
				ServiceID:      "web",
				ServiceName:    "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
			SkipNodeUpdate: true,
		}

		err = s.EnsureRegistration(11, req2)
		require.NoError(t, err)

		tx = s.db.Txn(false)
		defer tx.Abort()

		// Ensure the check was registered
		idx, check, err = s.NodeCheck("node1", "check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, check)
		require.Equal(t, uint64(10), idx)

		assertMaxIndexes(t, tx, map[string]uint64{
			// Spans across partitions/namespaces
			"nodes":                      9,
			"checks":                     10,
			"services":                   9,
			"kind_service_names.typical": 9,

			// partition+peering
			"kind_service_names.partition.gamma:typical":         9,
			"partition.gamma:peer.internal:checks":               10,
			"partition.gamma:peer.internal:nodes":                9,
			"partition.gamma:peer.internal:node.node1":           9,
			"partition.gamma:peer.internal:services":             9,
			"partition.gamma:peer.internal:service_kind.typical": 10,

			// partition+peering+namespace
			"kind_service_names.partition.gamma:namespace.foo:typical":         9,
			"partition.gamma:peer.internal:namespace.foo:checks":               10,
			"partition.gamma:peer.internal:namespace.foo:services":             9,
			"partition.gamma:peer.internal:namespace.foo:service.web":          10,
			"partition.gamma:peer.internal:namespace.foo:service_kind.typical": 10,
		},
			"partition",
			"partition.gamma:namespace",
		)
	})
}

func TestStateStore_Enterprise_Catalog_DeleteNode(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	t.Run("service-indexing", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "default", ns.Partition)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		assertMaxIndexes(t, tx, map[string]uint64{
			"nodes":                      9,
			"services":                   9,
			"kind_service_names.typical": 9,

			// Partition+peering specific
			"kind_service_names.partition.default:typical":         9,
			"partition.default:peer.internal:nodes":                9,
			"partition.default:peer.internal:node.node1":           9,
			"partition.default:peer.internal:service_kind.typical": 9,
			"partition.default:peer.internal:services":             9,

			// Partition+peering+namespace specific
			"kind_service_names.partition.default:namespace.foo:typical":         9,
			"partition.default:peer.internal:namespace.foo:services":             9,
			"partition.default:peer.internal:namespace.foo:service.redis":        9,
			"partition.default:peer.internal:namespace.foo:service_kind.typical": 9,
		},
			"partition.default:namespace",
		)

		tx.Abort()

		require.NoError(t, s.DeleteNode(20, "node1", nil, ""))

		idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.Nil(t, ns)
		require.Equal(t, uint64(20), idx)

		tx = s.db.Txn(false)
		defer tx.Abort()

		assertMaxIndexes(t, tx, map[string]uint64{
			"nodes":                      20,
			"checks":                     20,
			"services":                   20,
			"kind_service_names.typical": 20,

			// partition+peered
			"kind_service_names.partition.default:typical":            20,
			"partition.default:peer.internal:checks":                  20,
			"partition.default:peer.internal:nodes":                   20,
			"partition.default:peer.internal:node_last_extinction":    20,
			"partition.default:peer.internal:services":                20,
			"partition.default:peer.internal:service_kind.typical":    20,
			"partition.default:peer.internal:service_last_extinction": 20,

			// partition+peer+namespaced
			"kind_service_names.partition.default:namespace.foo:typical":            20,
			"partition.default:peer.internal:namespace.foo:checks":                  20,
			"partition.default:peer.internal:namespace.foo:services":                20,
			"partition.default:peer.internal:namespace.foo:service_kind.typical":    20,
			"partition.default:peer.internal:namespace.foo:service_last_extinction": 20,
		},
			"partition.default:namespace",
		)
	})

	t.Run("service-indexing-in-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		// make sure we have it in the store
		idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)
		require.Equal(t, "gamma", ns.Partition)
		require.Equal(t, "foo", ns.Namespace)
		require.Equal(t, "redis", ns.Service)
		require.Equal(t, uint64(9), idx)

		tx := s.db.Txn(false)
		defer tx.Abort()

		// all of these indexes should have been set
		assertMaxIndexes(t, tx, map[string]uint64{
			"nodes":                      9,
			"services":                   9,
			"kind_service_names.typical": 9,

			// partitioned+peered
			"kind_service_names.partition.gamma:typical":         9,
			"partition.gamma:peer.internal:nodes":                9,
			"partition.gamma:peer.internal:node.node1":           9,
			"partition.gamma:peer.internal:services":             9,
			"partition.gamma:peer.internal:service_kind.typical": 9,

			// partitioned+peered+namespaced
			"kind_service_names.partition.gamma:namespace.foo:typical":         9,
			"partition.gamma:peer.internal:namespace.foo:services":             9,
			"partition.gamma:peer.internal:namespace.foo:service.redis":        9,
			"partition.gamma:peer.internal:namespace.foo:service_kind.typical": 9,
		},
			"partition",
			"partition.gamma:namespace",
		)

		tx.Abort()

		require.NoError(t, s.DeleteNode(20, "node1", &acl.EnterpriseMeta{Partition: "gamma"}, ""))

		idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
		require.NoError(t, err)
		require.Nil(t, ns)
		require.Equal(t, uint64(20), idx)

		tx = s.db.Txn(false)
		defer tx.Abort()

		assertMaxIndexes(t, tx, map[string]uint64{
			"checks":                     20,
			"nodes":                      20,
			"services":                   20,
			"kind_service_names.typical": 20,

			// partitioned+peered
			"kind_service_names.partition.gamma:typical":            20,
			"partition.gamma:peer.internal:checks":                  20,
			"partition.gamma:peer.internal:nodes":                   20,
			"partition.gamma:peer.internal:node_last_extinction":    20,
			"partition.gamma:peer.internal:services":                20,
			"partition.gamma:peer.internal:namespace.foo:services":  20,
			"partition.gamma:peer.internal:service_kind.typical":    20,
			"partition.gamma:peer.internal:service_last_extinction": 20,

			// partitioned+peered+namespaced
			"kind_service_names.partition.gamma:namespace.foo:typical":            20,
			"partition.gamma:peer.internal:namespace.foo:checks":                  20,
			"partition.gamma:peer.internal:namespace.foo:service_kind.typical":    20,
			"partition.gamma:peer.internal:namespace.foo:service_last_extinction": 20,
		},
			"partition",
			"partition.gamma:namespace",
		)
	})

	// TODO(partitions): make a test case named delete-multi-partition like delete-multi-ns

	t.Run("delete-multi-ns", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		req = &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
		}

		require.NoError(t, s.EnsureRegistration(10, req))

		// make sure we have it in the store
		_, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)

		_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "bar"}, "")
		require.NoError(t, err)
		require.NotNil(t, ns)

		_, hc, err := s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.NotNil(t, hc)

		_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Namespace: "bar"}, "")
		require.NoError(t, err)
		require.NotNil(t, hc)

		require.NoError(t, s.DeleteNode(20, "node1", nil, ""))

		// make sure we have it in the store
		_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.Nil(t, ns)

		_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Namespace: "bar"}, "")
		require.NoError(t, err)
		require.Nil(t, ns)

		_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Namespace: "foo"}, "")
		require.NoError(t, err)
		require.Nil(t, hc)

		_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Namespace: "bar"}, "")
		require.NoError(t, err)
		require.Nil(t, hc)
	})

	t.Run("delete-multi-ns-in-partition", func(t *testing.T) {
		t.Parallel()

		s := testStateStore(t)
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "gamma"}, true))

		// Insert a shadow node with the same name in the default partition.
		{
			nodeID := makeRandomNodeID(t)
			req := &structs.RegisterRequest{
				ID:      nodeID,
				Node:    "node1",
				Address: "1.2.3.4",
			}

			require.NoError(t, s.EnsureRegistration(8, req))
		}

		nodeID := makeRandomNodeID(t)
		req := &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
		}

		require.NoError(t, s.EnsureRegistration(9, req))

		req = &structs.RegisterRequest{
			ID:      nodeID,
			Node:    "node1",
			Address: "1.2.3.4",
			Service: &structs.NodeService{
				ID:             "redis1",
				Service:        "redis",
				Port:           8080,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			Check: &structs.HealthCheck{
				Node:           "node1",
				CheckID:        "redis-check",
				ServiceID:      "redis1",
				ServiceName:    "redis",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			},
			EnterpriseMeta: acl.EnterpriseMeta{Partition: "gamma"},
		}

		require.NoError(t, s.EnsureRegistration(10, req))

		testutil.RunStep(t, "make sure we have it in the store", func(t *testing.T) {
			_, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)

			_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)

			_, hc, err := s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, hc)

			_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.NotNil(t, hc)
		})

		// Delete a shadow node in the default partition
		require.NoError(t, s.DeleteNode(20, "node1", nil, ""))

		testutil.RunStep(t, "make sure it did not clean up the node in all partitions", func(t *testing.T) {
			_, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)

			_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.NotNil(t, ns)

			_, hc, err := s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.NotNil(t, hc)

			_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.NotNil(t, hc)
		})

		// Delete the node in the gamma partition
		require.NoError(t, s.DeleteNode(20, "node1", &acl.EnterpriseMeta{Partition: "gamma"}, ""))

		testutil.RunStep(t, "make sure it is gone", func(t *testing.T) {
			_, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.Nil(t, ns)

			_, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.Nil(t, ns)

			_, hc, err := s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "foo"}, "")
			require.NoError(t, err)
			require.Nil(t, hc)

			_, hc, err = s.NodeCheck("node1", "redis-check", &acl.EnterpriseMeta{Partition: "gamma", Namespace: "bar"}, "")
			require.NoError(t, err)
			require.Nil(t, hc)
		})
	})
}

func TestStateStore_Enterprise_Catalog_DeleteService(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	t.Run("in default partition", func(t *testing.T) {
		testStateStore_Enterprise_Catalog_DeleteService(t, "default")
	})

	t.Run("in gamma partition", func(t *testing.T) {
		testStateStore_Enterprise_Catalog_DeleteService(t, "gamma")
	})
}

func testStateStore_Enterprise_Catalog_DeleteService(t *testing.T, partition string) {
	s := testStateStore(t)

	var nodeEntMeta acl.EnterpriseMeta
	if partition == "gamma" {
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "gamma"}, true))
		nodeEntMeta = acl.EnterpriseMeta{Partition: "gamma"}
	} else {
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
	}

	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		Check: &structs.HealthCheck{
			CheckID:        "redis-chk",
			ServiceName:    "redis",
			ServiceID:      "redis1",
			Type:           "ttl",
			Node:           "node1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		EnterpriseMeta: nodeEntMeta,
	}

	require.NoError(t, s.EnsureRegistration(9, req))

	// make sure we have it in the store
	idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, partition, ns.Partition)
	require.Equal(t, "foo", ns.Namespace)
	require.Equal(t, "redis", ns.Service)
	require.Equal(t, uint64(9), idx)

	tx := s.db.Txn(false)
	defer tx.Abort()

	partitionPrefix := "partition." + partition + ":"
	// TODO(peering) should test for peering combinations
	peeringPrefix := "peer." + structs.LocalPeerKeyword + ":"

	// all of these indexes should have been set
	assertMaxIndexes(t, tx, map[string]uint64{
		"checks":                     9,
		"nodes":                      9,
		"services":                   9,
		"kind_service_names.typical": 9,

		// partitioned+peered
		partitionPrefix + peeringPrefix + "checks":               9,
		partitionPrefix + peeringPrefix + "nodes":                9,
		partitionPrefix + peeringPrefix + "node.node1":           9,
		partitionPrefix + peeringPrefix + "services":             9,
		partitionPrefix + peeringPrefix + "service_kind.typical": 9,

		// partitioned+peered+namespaced
		"kind_service_names." + partitionPrefix + "namespace.foo:typical": 9,
		"kind_service_names." + partitionPrefix + "typical":               9,

		partitionPrefix + peeringPrefix + "namespace.foo:checks":               9,
		partitionPrefix + peeringPrefix + "namespace.foo:services":             9,
		partitionPrefix + peeringPrefix + "namespace.foo:service.redis":        9,
		partitionPrefix + peeringPrefix + "namespace.foo:service_kind.typical": 9,
	},
		"partition",
		partitionPrefix+"namespace",
	)

	tx.Abort()

	// register the same thing in the bar namespace
	req = &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
		Check: &structs.HealthCheck{
			Node:           "node1",
			CheckID:        "redis-chk",
			ServiceID:      "redis1",
			ServiceName:    "redis",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
		EnterpriseMeta: nodeEntMeta,
	}

	require.NoError(t, s.EnsureRegistration(10, req))

	require.NoError(t, s.DeleteService(20, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, ""))

	idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.Nil(t, ns)
	require.Equal(t, uint64(20), idx)

	idx, hc, err := s.NodeCheck("node1", "redis-chk", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.Nil(t, hc)
	require.EqualValues(t, 20, idx)

	tx = s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	assertMaxIndexes(t, tx, map[string]uint64{
		"checks":                     20,
		"nodes":                      20,
		"services":                   20,
		"kind_service_names.typical": 20,

		partitionPrefix + peeringPrefix + "checks":                  20,
		partitionPrefix + peeringPrefix + "nodes":                   20,
		partitionPrefix + peeringPrefix + "node.node1":              20,
		partitionPrefix + peeringPrefix + "services":                20,
		partitionPrefix + peeringPrefix + "service_kind.typical":    20,
		partitionPrefix + peeringPrefix + "service_last_extinction": 20,

		// partitioned+peered+namespaced
		partitionPrefix + peeringPrefix + "namespace.foo:services":                20,
		partitionPrefix + peeringPrefix + "namespace.bar:services":                10,
		partitionPrefix + peeringPrefix + "namespace.bar:service.redis":           10,
		partitionPrefix + peeringPrefix + "namespace.foo:service_kind.typical":    20,
		partitionPrefix + peeringPrefix + "namespace.bar:service_kind.typical":    10,
		partitionPrefix + peeringPrefix + "namespace.foo:service_last_extinction": 20,
		partitionPrefix + peeringPrefix + "namespace.foo:checks":                  20,
		partitionPrefix + peeringPrefix + "namespace.bar:checks":                  10,

		"kind_service_names." + partitionPrefix + "namespace.foo:typical": 20,
		"kind_service_names." + partitionPrefix + "namespace.bar:typical": 10,
		"kind_service_names." + partitionPrefix + "typical":               20,
	},
		"partition",
		partitionPrefix+"namespace",
	)

	// make sure the service in bar wasn't touched
	idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "bar"}, "")
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this was the idx the bar registration was made at. The modifications in foo shouldn't
	// affect it
	require.EqualValues(t, 10, idx)

	idx, hc, err = s.NodeCheck("node1", "redis-chk", &acl.EnterpriseMeta{Partition: partition, Namespace: "bar"}, "")
	require.NoError(t, err)
	require.NotNil(t, hc)
	require.EqualValues(t, 10, idx)
}

func TestStateStore_Enterprise_Catalog_DeleteCheck(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	t.Run("in default partition", func(t *testing.T) {
		testStateStore_Enterprise_Catalog_DeleteCheck(t, "default")
	})

	t.Run("in gamma partition", func(t *testing.T) {
		testStateStore_Enterprise_Catalog_DeleteCheck(t, "gamma")
	})
}

func testStateStore_Enterprise_Catalog_DeleteCheck(t *testing.T, partition string) {
	s := testStateStore(t)

	var nodeEntMeta acl.EnterpriseMeta
	if partition == "gamma" {
		require.NoError(t, s.PartitionWrite(2, &pbpartition.Partition{Name: "gamma"}))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "gamma"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "gamma"}, true))
		nodeEntMeta = acl.EnterpriseMeta{Partition: "gamma"}
	} else {
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo"}, true))
		require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))
	}

	nodeID := makeRandomNodeID(t)
	req := &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		Check: &structs.HealthCheck{
			CheckID:        "redis-chk",
			ServiceName:    "redis",
			ServiceID:      "redis1",
			Type:           "ttl",
			Node:           "node1",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
		},
		EnterpriseMeta: nodeEntMeta,
	}

	require.NoError(t, s.EnsureRegistration(9, req))

	// make sure we have it in the store
	idx, ns, err := s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, partition, ns.Partition)
	require.Equal(t, "foo", ns.Namespace)
	require.Equal(t, "redis", ns.Service)
	require.Equal(t, uint64(9), idx)

	tx := s.db.Txn(false)
	defer tx.Abort()

	partitionPrefix := "partition." + partition + ":"
	// TODO(peering) should test for peering combinations
	peeringPrefix := "peer." + structs.LocalPeerKeyword + ":"

	// all of these indexes should have been set
	assertMaxIndexes(t, tx, map[string]uint64{
		"nodes":                      9,
		"services":                   9,
		"checks":                     9,
		"kind_service_names.typical": 9,

		// partitioned+peered
		partitionPrefix + peeringPrefix + "nodes":                9,
		partitionPrefix + peeringPrefix + "node.node1":           9,
		partitionPrefix + peeringPrefix + "services":             9,
		partitionPrefix + peeringPrefix + "checks":               9,
		partitionPrefix + peeringPrefix + "service_kind.typical": 9,

		"kind_service_names." + partitionPrefix + "typical": 9,

		// partitioned+peered+namespaced
		partitionPrefix + peeringPrefix + "namespace.foo:services":             9,
		partitionPrefix + peeringPrefix + "namespace.foo:service.redis":        9,
		partitionPrefix + peeringPrefix + "namespace.foo:service_kind.typical": 9,
		partitionPrefix + peeringPrefix + "namespace.foo:checks":               9,

		"kind_service_names." + partitionPrefix + "namespace.foo:typical": 9,
	},
		"partition",
		partitionPrefix+"namespace",
	)

	tx.Abort()

	// register the same thing in the bar namespace
	req = &structs.RegisterRequest{
		ID:      nodeID,
		Node:    "node1",
		Address: "1.2.3.4",
		Service: &structs.NodeService{
			ID:             "redis1",
			Service:        "redis",
			Port:           8080,
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
		Check: &structs.HealthCheck{
			Node:           "node1",
			CheckID:        "redis-chk",
			ServiceID:      "redis1",
			ServiceName:    "redis",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
		},
		EnterpriseMeta: nodeEntMeta,
	}

	require.NoError(t, s.EnsureRegistration(10, req))

	require.NoError(t, s.DeleteCheck(20, "node1", "redis-chk", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, ""))

	// ensure the service is still there
	idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this call only uses the overall indices and ignores most of the per-service indexes. It seems odd
	// but this is what it did before so I plane to leave it be.
	require.Equal(t, uint64(9), idx)

	// ensure the check is gone.
	idx, hc, err := s.NodeCheck("node1", "redis-chk", &acl.EnterpriseMeta{Partition: partition, Namespace: "foo"}, "")
	require.NoError(t, err)
	require.Nil(t, hc)
	require.EqualValues(t, 20, idx)

	tx = s.db.Txn(false)
	defer tx.Abort()

	// all of these indexes should have been set
	assertMaxIndexes(t, tx, map[string]uint64{
		"checks":                     20,
		"nodes":                      10,
		"services":                   10,
		"kind_service_names.typical": 10,

		// partitioned+peered
		partitionPrefix + peeringPrefix + "nodes":                10,
		partitionPrefix + peeringPrefix + "node.node1":           10,
		partitionPrefix + peeringPrefix + "services":             10,
		partitionPrefix + peeringPrefix + "service_kind.typical": 20,

		// partitioned+peered+namespaced
		partitionPrefix + peeringPrefix + "namespace.foo:services":             9,
		partitionPrefix + peeringPrefix + "namespace.bar:services":             10,
		partitionPrefix + peeringPrefix + "namespace.foo:service.redis":        20,
		partitionPrefix + peeringPrefix + "namespace.bar:service.redis":        10,
		partitionPrefix + peeringPrefix + "namespace.foo:service_kind.typical": 20,
		partitionPrefix + peeringPrefix + "namespace.bar:service_kind.typical": 10,

		// Deleting a check at index 20 does not influence the kind_service_names index
		// because it tracks service names coming and going, not changes to related objects.
		"kind_service_names." + partitionPrefix + "namespace.foo:typical": 9,
		"kind_service_names." + partitionPrefix + "namespace.bar:typical": 10,
		"kind_service_names." + partitionPrefix + "typical":               10,

		partitionPrefix + peeringPrefix + "checks":               20,
		partitionPrefix + peeringPrefix + "namespace.foo:checks": 20,
		partitionPrefix + peeringPrefix + "namespace.bar:checks": 10,
	},
		"partition",
		partitionPrefix+"namespace",
	)

	// make sure the service in bar wasn't touched
	idx, ns, err = s.NodeService(nil, "node1", "redis1", &acl.EnterpriseMeta{Partition: partition, Namespace: "bar"}, "")
	require.NoError(t, err)
	require.NotNil(t, ns)
	// this was the idx the bar registration was made at. The modifications in foo shouldn't
	// affect it
	require.EqualValues(t, 10, idx)

	// ensure the check in bar wasn't touched.
	idx, hc, err = s.NodeCheck("node1", "redis-chk", &acl.EnterpriseMeta{Partition: partition, Namespace: "bar"}, "")
	require.NoError(t, err)
	require.NotNil(t, hc)
	require.EqualValues(t, 10, idx)
}

// setupEnterpriseCatalogData will insert a bunch of catalog data to be
// used for other testing. The following registrations are made:
//
// Resource  | Name                  | Index      | Other Information
// ----------+-----------------------+------------+-----------------------------------------------
// Namespace | foo                   | index      |
// Namespace | bar                   | index + 1  |
// Namespace | food                  | index + 2  |
// Node      | test-node             | index + 3  | Address 198.18.0.1 Meta "test-meta" = "yes"
// Check     | test-node-chk         | index + 3  |
// Service   | foo/redis             | index + 4  | Node: "test-node", Address: 198.18.0.2
// Check     | foo/redis-chk         | index + 4  | Node: "test-node"
// Service   | bar/redis             | index + 5  | Node: "test-node", Address: 198.18.0.2
// Check     | bar/redis-chk         | index + 5  | Node: "test-node"
// Service   | foo/api               | index + 6  | Node: "test-node", Tag: "connect"
// Check     | foo/api-chk           | index + 6  | Node: "test-node"
// Service   | foo/api-sidecar-proxy | index + 7  | Node: "test-node"
// Check     | foo/api-proxy-chk     | index + 7  | Node: "test-node"
// Service   | food/api              | index + 8  | Node: "test-node"
// Check     | food/api-chk          | index + 8  | Node: "test-node"
// Service   | food/redis            | index + 9  | Node: "test-node", Address: 198.18.0.2
// Check     | food/redis-chk        | index + 9  | Node: "test-node"
// Node      | test-node2            | index + 10 | Address 198.18.0.3 Meta "test-meta" = "no"
// Check     | test-node2-chk        | index + 10 |
// Service   | foo/db                | index + 11 | Node: "test-node2"
// Check     | foo/db-chk            | index + 11 | Node: "test-node2"
// Service   | bar/db                | index + 12 | Node: "test-node2"
// Check     | bar/db-chk            | index + 12 | Node: "test-node2"
//
// The registrations are done in order and the starting beginning index is
// set with a parameter to the function.
func setupEnterpriseCatalogData(t *testing.T, s *Store, index uint64) {
	// setup namespaces if they don't already exist
	namespaces := []string{"foo", "bar", "food"}

	for _, ns := range namespaces {
		require.NoError(t, s.NamespaceWrite(index, &pbnamespace.Namespace{Name: ns}, true))
		index += 1
	}

	fooMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
	foodMeta := structs.NewEnterpriseMetaInDefaultPartition("food")
	barMeta := structs.NewEnterpriseMetaInDefaultPartition("bar")

	registrations := []*structs.RegisterRequest{
		// Node - test-node
		{
			ID:             "e96a9455-60ea-4854-b271-b73622b83a07",
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			Address:        "198.18.0.1",
			NodeMeta: map[string]string{
				"test-meta": "yes",
			},
			Check: &structs.HealthCheck{
				CheckID:        "test-node-chk",
				Name:           "test-node-chk",
				Node:           "test-node",
				Type:           "ttl",
				Status:         "passing",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
		// Service foo/redis and Check foo/redis-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service bar/redis and Check bar/redis-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: barMeta,
			},
		},
		// Service foo/api and Check foo/api-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "api",
				Service:        "api",
				Port:           8080,
				EnterpriseMeta: fooMeta,
				Tags:           []string{"connect"},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-chk",
				Name:           "api-chk",
				ServiceName:    "api",
				ServiceID:      "api",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service foo/api-sidecar-proxy and check foo/api-proxy-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				Kind:           structs.ServiceKindConnectProxy,
				ID:             "api-sidecar-proxy",
				Service:        "api-sidecar-proxy",
				Port:           8080,
				EnterpriseMeta: fooMeta,
				Proxy: structs.ConnectProxyConfig{
					DestinationServiceID:   "api",
					DestinationServiceName: "api",
				},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-proxy-chk",
				Name:           "api-proxy-chk",
				ServiceName:    "api-sidecar-proxy",
				ServiceID:      "api-sidecar-proxy",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service food/api and Check food/api-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "api",
				Service:        "api",
				Port:           8080,
				EnterpriseMeta: foodMeta,
				Tags:           []string{"connect"},
			},
			Check: &structs.HealthCheck{
				CheckID:        "api-chk",
				Name:           "api-chk",
				ServiceName:    "api",
				ServiceID:      "api",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: foodMeta,
			},
		},
		// Service food/redis and Check food/redis-chk
		{
			Node:           "test-node",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: foodMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "redis-chk",
				Name:           "redis-chk",
				ServiceName:    "redis",
				ServiceID:      "redis",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node",
				EnterpriseMeta: foodMeta,
			},
		},
		// Node - test-node2
		{
			ID:             "8dfc8e25-5468-4750-bdd4-82dbec0cd1c0",
			Node:           "test-node2",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			Address:        "198.18.0.3",
			NodeMeta: map[string]string{
				"test-meta": "no",
			},
			Check: &structs.HealthCheck{
				CheckID:        "test-node2-chk",
				Name:           "test-node2-chk",
				Node:           "test-node2",
				Type:           "ttl",
				Status:         "passing",
				EnterpriseMeta: *structs.DefaultEnterpriseMetaInDefaultPartition(),
			},
		},
		// Service foo/db and Check foo/db-chk on test-node2
		{
			Node:           "test-node2",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "db",
				Service:        "db",
				Port:           8080,
				EnterpriseMeta: fooMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "db-chk",
				Name:           "db-chk",
				ServiceName:    "db",
				ServiceID:      "db",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node2",
				EnterpriseMeta: fooMeta,
			},
		},
		// Service bar/db and Check bar/db-chk on test-node2
		{
			Node:           "test-node2",
			EnterpriseMeta: *structs.NodeEnterpriseMetaInDefaultPartition(),
			SkipNodeUpdate: true,
			Service: &structs.NodeService{
				ID:             "db",
				Service:        "db",
				Port:           8080,
				EnterpriseMeta: barMeta,
			},
			Check: &structs.HealthCheck{
				CheckID:        "db-chk",
				Name:           "db-chk",
				ServiceName:    "db",
				ServiceID:      "db",
				Status:         "passing",
				Type:           "ttl",
				Node:           "test-node2",
				EnterpriseMeta: barMeta,
			},
		},
	}

	for _, registration := range registrations {
		require.NoError(t, s.EnsureRegistration(index, registration))
		index += 1
	}
}

// Lumping a bunch of Read-Only method tests into this one so I can do
// the setup once.
func TestStateStore_Enterprise_Catalog_ReadOnly(t *testing.T) {
	maybeSkipEntTest(t)

	s := testStateStore(t)
	setupEnterpriseCatalogData(t, s, 1)

	fooMeta := structs.NewEnterpriseMetaInDefaultPartition("foo")
	barMeta := structs.NewEnterpriseMetaInDefaultPartition("bar")
	foodMeta := structs.NewEnterpriseMetaInDefaultPartition("food")

	fooRedis := structs.NewServiceID("redis", &fooMeta)
	fooAPI := structs.NewServiceID("api", &fooMeta)
	fooAPIProxy := structs.NewServiceID("api-sidecar-proxy", &fooMeta)
	barRedis := structs.NewServiceID("redis", &barMeta)
	fooDB := structs.NewServiceID("db", &fooMeta)
	barDB := structs.NewServiceID("db", &barMeta)
	foodAPI := structs.NewServiceID("api", &foodMeta)
	foodRedis := structs.NewServiceID("redis", &foodMeta)

	fooRedisCheck := structs.NewCheckID("redis-chk", &fooMeta)
	fooAPICheck := structs.NewCheckID("api-chk", &fooMeta)
	fooAPIProxyCheck := structs.NewCheckID("api-proxy-chk", &fooMeta)
	barRedisCheck := structs.NewCheckID("redis-chk", &barMeta)
	nodeCheck := structs.NewCheckID("test-node-chk", structs.DefaultEnterpriseMetaInDefaultPartition())
	nodeCheck2 := structs.NewCheckID("test-node2-chk", structs.DefaultEnterpriseMetaInDefaultPartition())
	foodRedisCheck := structs.NewCheckID("redis-chk", &foodMeta)
	foodAPICheck := structs.NewCheckID("api-chk", &foodMeta)
	fooDBCheck := structs.NewCheckID("db-chk", &fooMeta)
	barDBCheck := structs.NewCheckID("db-chk", &barMeta)

	testMetaFilter := map[string]string{"test-meta": "yes"}

	t.Run("Services", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.Services(nil, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list all services with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.Services(nil, &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 4)
			require.Contains(t, services, "redis")
			require.Contains(t, services, "api")
			require.Contains(t, services, "api-sidecar-proxy")
			require.Contains(t, services, "db")
		})
	})

	t.Run("ServicesByNodeMeta", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServicesByNodeMeta(nil, testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list all services with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServicesByNodeMeta(nil, testMetaFilter, &barMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Contains(t, services, "redis")
		})
	})

	t.Run("maxIndexForService", func(t *testing.T) {
		tx := s.db.Txn(false)
		defer tx.Abort()

		// foo/redis index should be <index> + 4 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 5, maxIndexForService(tx, "redis", true, false, &fooMeta, ""))
		// bar/redis index should be <index> + 5 and we used a beginning index of 1
		// when setting up the data
		require.EqualValues(t, 6, maxIndexForService(tx, "redis", true, false, &barMeta, ""))
	})

	t.Run("ConnectServiceNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ConnectServiceNodes(nil, "api", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ConnectServiceNodes(nil, "api", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api-sidecar-proxy", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceNodes(nil, "api", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServiceNodes(nil, "api", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceTagNodes", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceTagNodes(nil, "api", []string{"connect"}, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.ServiceTagNodes(nil, "api", []string{"connect"}, &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 1)
			require.Equal(t, "api", services[0].ServiceName)
			require.Equal(t, "foo", services[0].EnterpriseMeta.Namespace)
		})
	})

	t.Run("ServiceAddressNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, services, err := s.ServiceAddressNodes(nil, "198.18.0.2", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, services, 3)

			var serviceIDs []structs.ServiceID
			for _, svc := range services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
				foodRedis,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, services, err := s.ServiceAddressNodes(nil, "198.18.0.2", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, services, 1)

			var serviceIDs []structs.ServiceID
			for _, svc := range services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// this should NOT return foodRedis
			expected := []structs.ServiceID{
				fooRedis,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})
	})

	t.Run("NodeService", func(t *testing.T) {
		t.Run("wildcard-no-service-found", func(t *testing.T) {
			_, _, err := s.NodeService(nil, "test-node", "redis", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})
		t.Run("found", func(t *testing.T) {
			_, service, err := s.NodeService(nil, "test-node", "redis", &fooMeta, "")
			require.NoError(t, err)
			require.NotNil(t, service)
			require.Equal(t, "foo", service.EnterpriseMeta.Namespace)
			require.Equal(t, "redis", service.Service)
		})
	})

	t.Run("NodeServices", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.NodeServices(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "Cannot list services by node with the wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.NodeServices(nil, "test-node", &barMeta, "")
			require.NoError(t, err)
			require.NotNil(t, services)
			// should NOT contain bar/db as that lives on test-node2
			require.Len(t, services.Services, 1)
			require.Contains(t, services.Services, "redis")
			require.Equal(t, "bar", services.Services["redis"].EnterpriseMeta.Namespace)
		})
	})

	t.Run("NodeServiceList", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, services, err := s.NodeServiceList(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 6)

			var serviceIDs []structs.ServiceID
			for _, svc := range services.Services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// should NOT contain the foo/db or bar/db services from test-node2
			expected := []structs.ServiceID{
				fooRedis,
				barRedis,
				fooAPI,
				fooAPIProxy,
				foodRedis,
				foodAPI,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})

		t.Run("good", func(t *testing.T) {
			_, services, err := s.NodeServiceList(nil, "test-node", &fooMeta, "")
			require.NoError(t, err)
			require.NotNil(t, services)
			require.Len(t, services.Services, 3)

			var serviceIDs []structs.ServiceID
			for _, svc := range services.Services {
				serviceIDs = append(serviceIDs, svc.CompoundServiceID())
			}

			// should NOT contain foodRedis and foodAPI
			// should NOT contain foo/db from test-node2
			expected := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
			}

			require.ElementsMatch(t, expected, serviceIDs)
		})
	})

	t.Run("NodeCheck", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, check, err := s.NodeCheck("test-node", "redis-chk", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Nil(t, check)
		})

		t.Run("good", func(t *testing.T) {
			_, check, err := s.NodeCheck("test-node", "redis-chk", &barMeta, "")
			require.NoError(t, err)
			require.NotNil(t, check)
			require.Equal(t, types.CheckID("redis-chk"), check.CheckID)
			require.Equal(t, "bar", check.EnterpriseMeta.Namespace)
		})
	})

	t.Run("NodeChecks", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.NodeChecks(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, checks, 7)

			var checkIDs []structs.CheckID
			for _, check := range checks {
				checkIDs = append(checkIDs, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expected, checkIDs)
		})

		t.Run("single-namespace", func(t *testing.T) {
			_, checks, err := s.NodeChecks(nil, "test-node", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 4)

			var checkIDs []structs.CheckID
			for _, check := range checks {
				checkIDs = append(checkIDs, check.CompoundCheckID())
			}

			// should NOT contain foodRedisCheck and foodAPICheck
			// should NOT contain the node check for test-node2
			expected := []structs.CheckID{
				// node-level checks are considered universal and applicable in
				// all namespaces
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
			}

			require.ElementsMatch(t, expected, checkIDs)
		})
	})

	t.Run("ServiceChecks", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceChecks(nil, "redis", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, checks, err := s.ServiceChecks(nil, "redis", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 1)
			require.Equal(t, "redis-chk", checks[0].Name)
			require.Equal(t, fooMeta, checks[0].EnterpriseMeta)
		})
	})

	t.Run("ServiceChecksByNodeMeta", func(t *testing.T) {
		t.Run("wildcard-error", func(t *testing.T) {
			_, _, err := s.ServiceChecksByNodeMeta(nil, "redis", testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, checks, err := s.ServiceChecksByNodeMeta(nil, "redis", testMetaFilter, &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 1)
			require.Equal(t, "redis-chk", checks[0].Name)
			require.Equal(t, fooMeta, checks[0].EnterpriseMeta)
		})
	})

	t.Run("ChecksInState", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, checks, 10)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				barRedisCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				foodAPICheck,
				foodRedisCheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", &barMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 2)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				barRedisCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("no-namespace-prefixing", func(t *testing.T) {
			_, checks, err := s.ChecksInState(nil, "any", &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 4)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			// should NOT contain foodAPICheck or foodRedisCheck
			expected := []structs.CheckID{
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				fooDBCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("ChecksInStateByNodeMeta", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, checks, err := s.ChecksInStateByNodeMeta(nil, "any", testMetaFilter, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, checks, 7)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, checks, err := s.ChecksInStateByNodeMeta(nil, "any", testMetaFilter, &barMeta, "")
			require.NoError(t, err)
			require.Len(t, checks, 1)

			var actual []structs.CheckID
			for _, check := range checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				barRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("CheckServiceNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, _, err := s.CheckServiceNodes(nil, "redis", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, nodes, err := s.CheckServiceNodes(nil, "redis", &barMeta, "")
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, barRedis, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)

			var actual []structs.CheckID
			for _, check := range nodes[0].Checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("CheckServiceTagNodes", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, _, err := s.CheckServiceTagNodes(nil, "redis", []string{"connect"}, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.Error(t, err)
			require.Contains(t, err.Error(), "cannot query using wildcard namespace")
		})

		t.Run("good", func(t *testing.T) {
			_, nodes, err := s.CheckServiceTagNodes(nil, "api", []string{"connect"}, &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, fooAPI, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)

			var actual []structs.CheckID
			for _, check := range nodes[0].Checks {
				actual = append(actual, check.CompoundCheckID())
			}

			expected := []structs.CheckID{
				nodeCheck,
				fooAPICheck,
			}

			require.ElementsMatch(t, expected, actual)
		})
	})

	t.Run("NodeInfo", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			// should NOT contain anything from test-node2
			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodAPI,
				foodRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodAPICheck,
				foodRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", &barMeta, "")
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				barRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})
	})

	t.Run("NodeDump", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodRedis,
				foodAPI,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, infos, err := s.NodeInfo(nil, "test-node", &barMeta, "")
			require.NoError(t, err)
			require.Len(t, infos, 1)
			info := infos[0]

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, svc := range info.Services {
				services = append(services, svc.CompoundServiceID())
			}
			for _, check := range info.Checks {
				checks = append(checks, check.CompoundCheckID())
			}

			expectedServices := []structs.ServiceID{
				barRedis,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				barRedisCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})
	})

	t.Run("ServiceDump", func(t *testing.T) {
		t.Run("wildcard", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, "", false, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, nodes, 8)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				fooAPIProxy,
				barRedis,
				foodRedis,
				foodAPI,
				fooDB,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				fooRedisCheck,
				fooAPICheck,
				fooAPIProxyCheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("wildcard-kind", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, structs.ServiceKindTypical, true, structs.WildcardEnterpriseMetaInDefaultPartition(), "")
			require.NoError(t, err)
			require.Len(t, nodes, 7)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				fooRedis,
				fooAPI,
				barRedis,
				foodRedis,
				foodAPI,
				fooDB,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				fooRedisCheck,
				fooAPICheck,
				barRedisCheck,
				foodRedisCheck,
				foodAPICheck,
				fooDBCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, "", false, &barMeta, "")
			require.NoError(t, err)
			require.Len(t, nodes, 2)

			var services []structs.ServiceID
			var checks []structs.CheckID

			for _, node := range nodes {
				if svc := node.Service; svc != nil {
					services = append(services, svc.CompoundServiceID())
				}

				for _, check := range node.Checks {
					cid := check.CompoundCheckID()
					found := false
					for _, existing := range checks {
						if existing == cid {
							found = true
							break
						}
					}
					if !found {
						checks = append(checks, check.CompoundCheckID())
					}
				}
			}

			expectedServices := []structs.ServiceID{
				barRedis,
				barDB,
			}

			expectedChecks := []structs.CheckID{
				nodeCheck,
				nodeCheck2,
				barRedisCheck,
				barDBCheck,
			}

			require.ElementsMatch(t, expectedServices, services)
			require.ElementsMatch(t, expectedChecks, checks)
		})

		t.Run("single-ns-kind", func(t *testing.T) {
			_, nodes, err := s.ServiceDump(nil, structs.ServiceKindConnectProxy, true, &fooMeta, "")
			require.NoError(t, err)
			require.Len(t, nodes, 1)
			require.NotNil(t, nodes[0].Service)
			require.Equal(t, fooAPIProxy, nodes[0].Service.CompoundServiceID())
			require.Len(t, nodes[0].Checks, 2)
			var checks []structs.CheckID
			for _, check := range nodes[0].Checks {
				cid := check.CompoundCheckID()
				found := false
				for _, existing := range checks {
					if existing == cid {
						found = true
						break
					}
				}
				if !found {
					checks = append(checks, check.CompoundCheckID())
				}
			}
			require.ElementsMatch(t, []structs.CheckID{fooAPIProxyCheck, nodeCheck}, checks)
		})
	})
}

func TestStateStore_Enterprise_Catalog_TerminatingGatewayServices(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "foo"}))
	require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo", Partition: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar", Partition: "bar"}, true))

	fooMeta := acl.EnterpriseMeta{Partition: "foo", Namespace: "foo"}
	wsFoo := memdb.NewWatchSet()

	barMeta := acl.EnterpriseMeta{Partition: "bar", Namespace: "bar"}
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced access to gateways", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services: []structs.LinkedService{
				{
					Name: "web",
				},
			},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(3, terminatingFoo))

		terminatingBar := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: barMeta,
			Services: []structs.LinkedService{
				{
					Name: "web",
				},
			},
		}
		require.NoError(t, terminatingBar.Normalize())
		require.NoError(t, s.EnsureConfigEntry(4, terminatingBar))

		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("web", &fooMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		}
		require.Equal(t, expect, gs)

		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("truncation in single namespace", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services:       []structs.LinkedService{},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(5, terminatingFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// association in foo namespace should have been truncated
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))
		require.Len(t, gs, 0)

		// bar namespace should not have been affected
		wsBar = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("wildcard service name", func(t *testing.T) {
		terminatingFoo := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Services: []structs.LinkedService{
				{
					Name: "*",
				},
			},
		}
		require.NoError(t, terminatingFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, terminatingFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// these should not be any services since none are registered
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(6))
		require.Len(t, gs, 0)

		// Register a service covered by wildcard in foo ns
		redisReq := &structs.RegisterRequest{
			Node:           "test-node",
			EnterpriseMeta: fooMeta,
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(7, redisReq))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since redis was registered in foo, its mapping should be returned
		wsFoo = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("redis", &fooMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 7,
					ModifyIndex: 7,
				},
				FromWildcard: true,
				ServiceKind:  structs.GatewayServiceKindService,
			},
		}
		require.Equal(t, expect, gs)

		// register a service not covered by wildcard (not in foo namespace)
		mysqlReq := &structs.RegisterRequest{
			Node:           "test-node",
			EnterpriseMeta: barMeta,
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlReq))

		// Neither gateway should have been updated
		require.False(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since mysql is not covered by the wildcard the response should not have changed
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))
		require.Equal(t, expect, gs)

		// delete service covered by wildcard
		require.NoError(t, s.DeleteService(9, "test-node", "redis", &fooMeta, ""))

		// only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// associations for gateway in foo should have been truncated
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))
		require.Len(t, gs, 0)

		// gateway in namespace bar should still have original mapping
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindTerminatingGateway,
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})
}

func TestStateStore_Enterprise_Catalog_IngressGatewayServices(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.PartitionWrite(0, &pbpartition.Partition{Name: "foo"}))
	require.NoError(t, s.PartitionWrite(1, &pbpartition.Partition{Name: "bar"}))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "foo", Partition: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(3, &pbnamespace.Namespace{Name: "bar", Partition: "bar"}, true))

	fooMeta := acl.EnterpriseMeta{Partition: "foo", Namespace: "foo"}
	wsFoo := memdb.NewWatchSet()

	barMeta := acl.EnterpriseMeta{Partition: "bar", Namespace: "bar"}
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced access to gateways", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "web",
						},
					},
				},
			},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(3, ingressFoo))

		ingressBar := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: barMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "web",
						},
					},
				},
			},
		}
		require.NoError(t, ingressBar.Normalize())
		require.NoError(t, s.EnsureConfigEntry(4, ingressBar))

		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("web", &fooMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		}
		require.Equal(t, expect, gs)

		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(4))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("truncation in single namespace", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners:      []structs.IngressListener{},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(5, ingressFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// association in foo namespace should have been truncated
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))
		require.Len(t, gs, 0)

		// bar namespace should not have been affected
		wsBar = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(5))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})

	t.Run("wildcard service name", func(t *testing.T) {
		ingressFoo := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway",
			EnterpriseMeta: fooMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name: "*",
						},
					},
				},
			},
		}
		require.NoError(t, ingressFoo.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, ingressFoo))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// these should not be any services since none are registered
		wsFoo = memdb.NewWatchSet()
		idx, gs, err := s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(6))
		require.Len(t, gs, 0)

		// Register a service covered by wildcard in foo ns
		redisReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "redis",
				Service:        "redis",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
			EnterpriseMeta: fooMeta,
		}
		require.NoError(t, s.EnsureRegistration(7, redisReq))

		// Only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since redis was registered in foo, its mapping should be returned
		wsFoo = memdb.NewWatchSet()
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))

		expect := structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &fooMeta),
				Service:     structs.NewServiceName("redis", &fooMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 7,
					ModifyIndex: 7,
				},
				FromWildcard: true,
				ServiceKind:  structs.GatewayServiceKindService,
			},
		}
		require.Equal(t, expect, gs)

		// register a service not covered by wildcard (not in foo namespace)
		mysqlReq := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
			EnterpriseMeta: barMeta,
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlReq))

		// Neither gateway should have been updated
		require.False(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// since mysql is not covered by the wildcard the response should not have changed
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(7))
		require.Equal(t, expect, gs)

		// delete service covered by wildcard
		require.NoError(t, s.DeleteService(9, "test-node", "redis", &fooMeta, ""))

		// only gateway in namespace foo was updated
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// associations for gateway in foo should have been truncated
		idx, gs, err = s.GatewayServices(wsFoo, "gateway", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))
		require.Len(t, gs, 0)

		// gateway in namespace bar should still have original mapping
		idx, gs, err = s.GatewayServices(wsBar, "gateway", &barMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(9))

		expect = structs.GatewayServices{
			{
				Gateway:     structs.NewServiceName("gateway", &barMeta),
				Service:     structs.NewServiceName("web", &barMeta),
				GatewayKind: structs.ServiceKindIngressGateway,
				Protocol:    "tcp",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 4,
					ModifyIndex: 4,
				},
			},
		}
		require.Equal(t, expect, gs)
	})
}

func TestStateStore_Enterprise_Catalog_CheckConnectServiceNodes_Terminating(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}

	// Register east terminating gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: fooMeta,
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		terminatingWest := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: barMeta,
				},
			},
		}
		require.NoError(t, terminatingWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, terminatingWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("east-gw-check"), nodes[0].Checks[0].CheckID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("west-gw-check"), nodes[0].Checks[0].CheckID)

		// foo namespace should not have been affected
		idx, nodes, err = s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("east-gw-check"), nodes[0].Checks[0].CheckID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta, ""))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.CheckConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
		require.Equal(t, types.CheckID("west-gw-check"), nodes[0].Checks[0].CheckID)
	})
}

func TestStateStore_Enterprise_Catalog_ServiceNodes_Terminating(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}

	// Register east terminating gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: fooMeta,
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		terminatingWest := &structs.TerminatingGatewayConfigEntry{
			Kind:           structs.TerminatingGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Services: []structs.LinkedService{
				{
					Name:           "mysql",
					EnterpriseMeta: barMeta,
				},
			},
		}
		require.NoError(t, terminatingWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, terminatingWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node)
		require.Equal(t, "gateway-east", nodes[0].ServiceID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.ConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node)
		require.Equal(t, "gateway-west", nodes[0].ServiceID)

		// foo namespace should not have been affected
		idx, nodes, err = s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node)
		require.Equal(t, "gateway-east", nodes[0].ServiceID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta, ""))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.ConnectServiceNodes(wsFoo, "mysql", &fooMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.ConnectServiceNodes(wsBar, "mysql", &barMeta, "")
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node)
		require.Equal(t, "gateway-west", nodes[0].ServiceID)
	})
}

func TestStateStore_Enterprise_Catalog_CheckIngressServiceNodes(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	s := testStateStore(t)
	require.NoError(t, s.NamespaceWrite(1, &pbnamespace.Namespace{Name: "foo"}, true))
	require.NoError(t, s.NamespaceWrite(2, &pbnamespace.Namespace{Name: "bar"}, true))

	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}
	barMeta := acl.EnterpriseMeta{Namespace: "bar"}

	// Register east ingress gateway nodes
	// East gateway is associated with mysql in foo namespace
	// Also add config entry for west gateway associating it with mysql in bar namespace
	{
		require.NoError(t, s.EnsureNode(3, &structs.Node{Node: "east-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(4, "east-node", &structs.NodeService{
			ID:             "gateway-east",
			Service:        "gateway-east",
			Port:           8443,
			Address:        "198.18.0.3",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 5, "east-node", "gateway-east", "east-gw-check", api.HealthPassing)

		eastConfig := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway-east",
			EnterpriseMeta: defaultMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name:           "mysql",
							EnterpriseMeta: fooMeta,
						},
					},
				},
			},
		}
		require.NoError(t, eastConfig.Normalize())
		require.NoError(t, s.EnsureConfigEntry(6, eastConfig))

		ingressWest := &structs.IngressGatewayConfigEntry{
			Kind:           structs.IngressGateway,
			Name:           "gateway-west",
			EnterpriseMeta: defaultMeta,
			Listeners: []structs.IngressListener{
				{
					Services: []structs.IngressService{
						{
							Name:           "mysql",
							EnterpriseMeta: barMeta,
						},
					},
				},
			},
		}
		require.NoError(t, ingressWest.Normalize())
		require.NoError(t, s.EnsureConfigEntry(7, ingressWest))
	}

	// Register the associated typical services in each namespace
	{
		mysqlFoo := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: fooMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(8, mysqlFoo))

		mysqlBar := &structs.RegisterRequest{
			Node: "test-node",
			Service: &structs.NodeService{
				ID:             "mysql",
				Service:        "mysql",
				Port:           8080,
				Address:        "198.18.0.2",
				EnterpriseMeta: barMeta,
			},
		}
		require.NoError(t, s.EnsureRegistration(9, mysqlBar))
	}

	wsFoo := memdb.NewWatchSet()
	wsBar := memdb.NewWatchSet()

	t.Run("namespaced service query", func(t *testing.T) {
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)

		wsBar = memdb.NewWatchSet()
		idx, nodes, err = s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(9), idx)
		require.Len(t, nodes, 0)
	})

	t.Run("namespaced gateway registration", func(t *testing.T) {
		require.NoError(t, s.EnsureNode(10, &structs.Node{Node: "west-node", Address: "127.0.0.1"}))
		require.NoError(t, s.EnsureService(11, "west-node", &structs.NodeService{
			ID:             "gateway-west",
			Service:        "gateway-west",
			Port:           8443,
			Address:        "198.18.0.4",
			EnterpriseMeta: defaultMeta,
		}))
		testRegisterCheck(t, s, 12, "west-node", "gateway-west", "west-gw-check", api.HealthPassing)

		// only service in ns bar was associated with new gateway
		require.False(t, watchFired(wsFoo))
		require.True(t, watchFired(wsBar))

		// bar namespace should contain new gateway
		wsBar = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)

		// foo namespace should not have been affected
		idx, nodes, err = s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(8), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "east-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-east", nodes[0].Service.ID)
	})

	t.Run("namespaced gateway deletion", func(t *testing.T) {
		require.NoError(t, s.DeleteService(13, "east-node", "gateway-east", &defaultMeta, ""))

		// only service in ns foo was associated with deleted gateway
		require.True(t, watchFired(wsFoo))
		require.False(t, watchFired(wsBar))

		// no connect nodes should be available for foo/mysql after gateway deregistration
		wsFoo = memdb.NewWatchSet()
		idx, nodes, err := s.CheckIngressServiceNodes(wsFoo, "mysql", &fooMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(13), idx)
		require.Len(t, nodes, 0)

		// bar namespace should not have been affected
		idx, nodes, err = s.CheckIngressServiceNodes(wsBar, "mysql", &barMeta)
		require.NoError(t, err)
		require.Equal(t, uint64(12), idx)

		require.Len(t, nodes, 1)
		require.Equal(t, "west-node", nodes[0].Node.Node)
		require.Equal(t, "gateway-west", nodes[0].Service.ID)
	})
}
