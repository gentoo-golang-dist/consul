//go:build consulent
// +build consulent

package connect

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnterprise_SpiffeIDAgentURI(t *testing.T) {
	t.Run("default partition", func(t *testing.T) {
		agent := &SpiffeIDAgent{
			Host:       "1234.consul",
			Datacenter: "dc1",
			Agent:      "123",
		}

		require.Equal(t, "spiffe://1234.consul/agent/client/dc/dc1/id/123", agent.URI().String())
	})

	t.Run("other partition", func(t *testing.T) {
		agent := &SpiffeIDAgent{
			Host:       "1234.consul",
			Partition:  "foobar",
			Datacenter: "dc1",
			Agent:      "123",
		}

		require.Equal(t, "spiffe://1234.consul/ap/foobar/agent/client/dc/dc1/id/123", agent.URI().String())
	})
}
