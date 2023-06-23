//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpeering"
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

func testRegisterPeeringWithPartition(t *testing.T, s *Store, idx uint64, name, partition string) *pbpeering.Peering {
	uuid, err := uuid.GenerateUUID()
	require.NoError(t, err)
	peering := &pbpeering.Peering{Name: name, ID: uuid, Partition: partition}
	err = s.PeeringWrite(idx, &pbpeering.PeeringWriteRequest{Peering: peering})
	require.NoError(t, err)
	return peering
}
