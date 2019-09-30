// +build consulent

package consul

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/agentpb"

	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestLeader_CreateDefaultNamespace(t *testing.T) {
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
