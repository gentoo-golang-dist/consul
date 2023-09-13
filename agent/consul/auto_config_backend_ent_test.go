//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAutoConfigBackend_DatacenterJoinAddresses_Enterprise(t *testing.T) {
	maybeSkipEntTest(t)

	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	topology := testSetupLANServersAndClients(t, testLANTopologyConfig{
		Servers:          3,
		PartitionClients: map[string]int{"ap1": 0},
		SegmentClients:   map[string]int{"alpha": 0},
	})

	backend := autoConfigBackend{Server: topology.Servers[0]}

	t.Run("double default", func(t *testing.T) {
		var expected []string
		for _, srv := range topology.Servers {
			expected = append(expected, fmt.Sprintf("127.0.0.1:%d", srv.config.SerfLANConfig.MemberlistConfig.BindPort))
		}

		actual, err := backend.DatacenterJoinAddresses("", "")
		require.NoError(t, err)
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("in a partition", func(t *testing.T) {
		var expected []string
		for _, srv := range topology.Servers {
			expected = append(expected, fmt.Sprintf("127.0.0.1:%d", srv.config.SerfLANConfig.MemberlistConfig.BindPort))
		}

		actual, err := backend.DatacenterJoinAddresses("ap1", "")
		require.NoError(t, err)
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("in a segment", func(t *testing.T) {
		var expected []string
		for _, srv := range topology.Servers {
			expected = append(expected, srv.LANSegmentAddr("alpha"))
		}

		actual, err := backend.DatacenterJoinAddresses("", "alpha")
		require.NoError(t, err)
		require.ElementsMatch(t, expected, actual)
	})
}
