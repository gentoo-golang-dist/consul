//go:build consulent
// +build consulent

package state

import (
	"strings"

	"github.com/hashicorp/consul/agent/structs"
)

func (nst nodeServiceTuple) nodeTuple() nodeTuple {
	return nodeTuple{
		Node:      strings.ToLower(nst.Node),
		Partition: nst.EntMeta.PartitionOrDefault(),
		PeerName:  nst.PeerName,
	}
}

func newNodeTupleFromNode(node *structs.Node) nodeTuple {
	return nodeTuple{
		Node:      strings.ToLower(node.Node),
		Partition: node.PartitionOrDefault(),
		PeerName:  node.PeerName,
	}
}

func newNodeTupleFromHealthCheck(hc *structs.HealthCheck) nodeTuple {
	return nodeTuple{
		Node:      strings.ToLower(hc.Node),
		Partition: hc.PartitionOrDefault(),
		PeerName:  hc.PeerName,
	}
}

// String satisfies the stream.Subject interface.
func (s EventSubjectService) String() string {
	partition := s.EnterpriseMeta.PartitionOrDefault()
	if v := s.overridePartition; v != "" {
		partition = strings.ToLower(v)
	}

	namespace := s.EnterpriseMeta.NamespaceOrDefault()
	if v := s.overrideNamespace; v != "" {
		namespace = strings.ToLower(v)
	}

	key := s.Key
	if v := s.overrideKey; v != "" {
		key = v
	}
	key = strings.ToLower(key)

	if s.PeerName == "" {
		return partition + "/" + namespace + "/" + key
	}
	return partition + "/" + s.PeerName + "/" + namespace + "/" + key
}
