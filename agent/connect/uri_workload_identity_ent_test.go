//go:build consulent
// +build consulent

package connect

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnterprise_SpiffeIDWorkloadURI(t *testing.T) {
	t.Run("default partition; default namespace", func(t *testing.T) {
		wl := &SpiffeIDWorkloadIdentity{
			TrustDomain:      "1234.consul",
			WorkloadIdentity: "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/default/ns/default/identity/web", wl.URI().String())
	})

	t.Run("other partition; default namespace", func(t *testing.T) {
		wl := &SpiffeIDWorkloadIdentity{
			TrustDomain:      "1234.consul",
			Partition:        "other",
			WorkloadIdentity: "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/other/ns/default/identity/web", wl.URI().String())
	})

	t.Run("default partition; other namespace", func(t *testing.T) {
		wl := &SpiffeIDWorkloadIdentity{
			TrustDomain:      "1234.consul",
			Namespace:        "bizarro",
			WorkloadIdentity: "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/default/ns/bizarro/identity/web", wl.URI().String())
	})

	t.Run("other partition; other namespace", func(t *testing.T) {
		wl := &SpiffeIDWorkloadIdentity{
			TrustDomain:      "1234.consul",
			Partition:        "other",
			Namespace:        "bizarro",
			WorkloadIdentity: "web",
		}
		require.Equal(t, "spiffe://1234.consul/ap/other/ns/bizarro/identity/web", wl.URI().String())
	})
}
