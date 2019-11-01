// +build consulent

package consul

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestLeader_CreateDefaultNamespace(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Build = "1.7.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	_, ns, err := s1.fsm.State().NamespaceRead(nil, agentpb.NamespaceDefaultName)

	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, agentpb.NamespaceDefaultName, ns.Name)
	require.Nil(t, ns.ACLs)
}

func TestReplication_Namespaces(t *testing.T) {
	maybeSkipEntTest(t)
	t.Parallel()
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.PrimaryDatacenter = "dc1"
		c.Build = "1.7.0"
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	client := rpcClient(t, s1)
	defer client.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc2"
		c.Build = "1.7.0"
		c.PrimaryDatacenter = "dc1"
		c.NamespaceReplicationRate = 100
		c.NamespaceReplicationBurst = 100
		c.NamespaceReplicationApplyLimit = 1000000
		c.NamespaceDeletionRoundRate = 10
		c.NamespaceDeletionRoundBurst = 100
		c.NamespaceDeletionApplyRate = 1000000
	})
	testrpc.WaitForLeader(t, s2.RPC, "dc2")
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	// Try to join.
	joinWAN(t, s2, s1)
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s1.RPC, "dc2")

	// Create some new configuration entries
	for i := 0; i < 50; i++ {
		arg := agentpb.NamespaceWriteRequest{
			TargetDatacenter: agentpb.TargetDatacenter{Datacenter: "dc1"},
			Namespace: agentpb.Namespace{
				Name: fmt.Sprintf("ns-%d", i),
			},
		}

		out := agentpb.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	checkSame := func(t *retry.R, expectedNamespaces int) error {
		_, remote, err := s1.fsm.State().NamespaceList(nil)
		require.NoError(t, err)
		_, local, err := s2.fsm.State().NamespaceList(nil)
		require.NoError(t, err)

		require.Len(t, local, expectedNamespaces)
		require.Len(t, remote, expectedNamespaces)
		for i, ns := range remote {
			require.Equal(t, ns.Name, local[i].Name)
			require.Equal(t, ns.Description, local[i].Description)
		}
		return nil
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we just created
		checkSame(r, 51)
	})

	// Update those namespaces
	for i := 0; i < 50; i++ {
		arg := agentpb.NamespaceWriteRequest{
			TargetDatacenter: agentpb.TargetDatacenter{Datacenter: "dc1"},
			Namespace: agentpb.Namespace{
				Name:        fmt.Sprintf("ns-%d", i),
				Description: fmt.Sprintf("ns-%d-desc", i),
			},
		}

		out := agentpb.Namespace{}
		require.NoError(t, s1.RPC("Namespace.Write", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		// default + 50 we created
		checkSame(r, 51)
	})

	// stop deferred deletion in the secondary
	s2.stopNamespaceDeferredDeletion()

	// delete the namespaces
	for i := 0; i < 50; i++ {
		arg := agentpb.NamespaceDeleteRequest{
			TargetDatacenter: agentpb.TargetDatacenter{Datacenter: "dc1"},
			Name:             fmt.Sprintf("ns-%d", i),
		}

		var out struct{}
		require.NoError(t, s1.RPC("Namespace.Delete", &arg, &out))
	}

	// Wait for the replica to converge.
	retry.Run(t, func(r *retry.R) {
		checkSame(r, 51)
		_, local, err := s2.fsm.State().NamespaceList(nil)
		require.NoError(r, err)
		deletedCount := 0
		for _, ns := range local {
			if !ns.IsActive() {
				deletedCount++
			}
		}
		require.Equal(r, 50, deletedCount)
	})

	s2.startNamespaceDeferredDeletion()

	retry.Run(t, func(r *retry.R) {
		// all the deleted namespaces should be removed
		checkSame(r, 1)
	})
}
