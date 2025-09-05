//go:build consulent

package consul

import (
	"testing"

	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestDatacenterSupportsNamespaces(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	_, s1 := testServer(t)
	defer s1.Shutdown()

	_, c1 := testClient(t)
	defer c1.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	// Try to join
	joinLAN(t, c1, s1)
	testrpc.WaitForTestAgent(t, c1.RPC, "dc1")

	require.True(t, c1.DatacenterSupportsNamespaces())
}
