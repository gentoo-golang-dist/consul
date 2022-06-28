//go:build consulent
// +build consulent

package state

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func testIndexerTableCoordinates() map[string]indexerTestCase {
	return map[string]indexerTestCase{
		indexID: {
			read: indexValue{
				source: CoordinateQuery{
					Node:      "NoDeId",
					Segment:   "SeGmEnT",
					Partition: "Ap1",
				},
				expected: []byte("ap1\x00nodeid\x00segment\x00"),
			},
			write: indexValue{
				source: &structs.Coordinate{
					Node:      "NoDeId",
					Segment:   "SeGmEnT",
					Partition: "Ap1",
				},
				expected: []byte("ap1\x00nodeid\x00segment\x00"),
			},
			prefix: []indexValue{
				{
					source:   (*acl.EnterpriseMeta)(nil),
					expected: []byte("default\x00"),
				},
				{
					source:   acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					expected: []byte("ap1\x00"),
				},
				{
					source: Query{
						Value:          "NoDeId",
						EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1", Namespace: "Ns1"},
					},
					expected: []byte("ap1\x00nodeid\x00"),
				},
			},
		},
		indexNode: {
			read: indexValue{
				source: Query{
					Value:          "NoDeId",
					EnterpriseMeta: acl.EnterpriseMeta{Partition: "Ap1"},
				},
				expected: []byte("ap1\x00nodeid\x00"),
			},
			write: indexValue{
				source: &structs.Coordinate{
					Node:      "NoDeId",
					Partition: "Ap1",
				},
				expected: []byte("ap1\x00nodeid\x00"),
			},
		},
	}
}
