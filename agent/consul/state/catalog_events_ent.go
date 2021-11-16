//go:build consulent
// +build consulent

package state

import "github.com/hashicorp/consul/agent/structs"

func (nst nodeServiceTuple) nodeTuple() nodeTuple {
	return nodeTuple{Node: nst.Node, Partition: nst.EntMeta.PartitionOrDefault()}
}

func newNodeTupleFromNode(node *structs.Node) nodeTuple {
	return nodeTuple{
		Node:      node.Node,
		Partition: node.PartitionOrDefault(),
	}
}

func newNodeTupleFromHealthCheck(hc *structs.HealthCheck) nodeTuple {
	return nodeTuple{
		Node:      hc.Node,
		Partition: hc.PartitionOrDefault(),
	}
}
