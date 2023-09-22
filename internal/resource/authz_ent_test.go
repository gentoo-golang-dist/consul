//go:build consulent
// +build consulent

package resource

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func TestAuthorizerContext_Enterprise(t *testing.T) {
	t.Run("no peer", func(t *testing.T) {
		require.Equal(t,
			&acl.AuthorizerContext{
				Partition: "foo",
				Namespace: "bar",
			},
			AuthorizerContext(&pbresource.Tenancy{
				Partition: "foo",
				Namespace: "bar",
			}),
		)
	})

	t.Run("with local peer", func(t *testing.T) {
		require.Equal(t,
			&acl.AuthorizerContext{
				Partition: "foo",
				Namespace: "bar",
			},
			AuthorizerContext(&pbresource.Tenancy{
				Partition: "foo",
				Namespace: "bar",
				PeerName:  "local",
			}),
		)
	})

	t.Run("with non-local peer", func(t *testing.T) {
		require.Equal(t,
			&acl.AuthorizerContext{
				Partition: "foo",
				Namespace: "bar",
				Peer:      "remote",
			},
			AuthorizerContext(&pbresource.Tenancy{
				Partition: "foo",
				Namespace: "bar",
				PeerName:  "remote",
			}),
		)
	})
}
