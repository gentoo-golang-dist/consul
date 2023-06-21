//go:build consulent
// +build consulent

package connect

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnterprise_SpiffeIDServiceURI(t *testing.T) {
	t.Run("default partition; default namespace", func(t *testing.T) {
		svc := &SpiffeIDService{
			Host:       "1234.consul",
			Datacenter: "dc1",
			Service:    "web",
		}
		require.Equal(t, "spiffe://1234.consul/ns/default/dc/dc1/svc/web", svc.URI().String())
	})

	t.Run("other partition; default namespace", func(t *testing.T) {
		svc := &SpiffeIDService{
			Host:       "1234.consul",
			Partition:  "other",
			Datacenter: "dc1",
			Service:    "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/other/ns/default/dc/dc1/svc/web", svc.URI().String())
	})

	t.Run("default partition; other namespace", func(t *testing.T) {
		svc := &SpiffeIDService{
			Host:       "1234.consul",
			Namespace:  "bizarro",
			Datacenter: "dc1",
			Service:    "web",
		}
		require.Equal(t, "spiffe://1234.consul/ns/bizarro/dc/dc1/svc/web", svc.URI().String())
	})

	t.Run("other partition; other namespace", func(t *testing.T) {
		svc := &SpiffeIDService{
			Host:       "1234.consul",
			Partition:  "other",
			Namespace:  "bizarro",
			Datacenter: "dc1",
			Service:    "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/other/ns/bizarro/dc/dc1/svc/web", svc.URI().String())
	})
}
