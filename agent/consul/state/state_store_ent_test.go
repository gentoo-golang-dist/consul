//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
)

func testRegisterNodeWithPartition(t *testing.T, s *Store, idx uint64, nodeID string, partition string) {
	testRegisterNodeOpts(t, s, idx, nodeID, regNodeWithPartition(partition))
}

func regNodeWithPartition(partition string) func(*structs.Node) error {
	return func(node *structs.Node) error {
		node.Partition = partition
		return nil
	}
}
