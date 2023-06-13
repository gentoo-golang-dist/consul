//go:build consulent
// +build consulent

package leafcert

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestConnectCALeafRequest_Key_Enterprise(t *testing.T) {
	key := func(r ConnectCALeafRequest) string {
		return r.Key()
	}
	t.Run("service", func(t *testing.T) {
		t.Run("namespaced", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
			}
			r2 := ConnectCALeafRequest{
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
			}
			require.NotEqual(t, key(r1), key(r2))
		})
		t.Run("partitioned", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
			}
			r2 := ConnectCALeafRequest{
				Service:        "web",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
			}
			require.NotEqual(t, key(r1), key(r2))
		})
	})
	t.Run("agent", func(t *testing.T) {
		t.Run("namespace ignored", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Agent:          "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ignored"},
			}
			r2 := ConnectCALeafRequest{
				Agent:          "web",
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "super ignored"},
			}
			require.Equal(t, key(r1), key(r2))
		})
		t.Run("partitioned", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Agent:          "web",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
			}
			r2 := ConnectCALeafRequest{
				Agent:          "web",
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
			}
			require.NotEqual(t, key(r1), key(r2))
		})
	})
	t.Run("kind", func(t *testing.T) {
		t.Run("namespace ignored", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Kind:           structs.ServiceKindMeshGateway,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ignored"},
			}
			r2 := ConnectCALeafRequest{
				Kind:           structs.ServiceKindMeshGateway,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "super ignored"},
			}
			require.Equal(t, key(r1), key(r2))
		})
		t.Run("partitioned", func(t *testing.T) {
			r1 := ConnectCALeafRequest{
				Kind:           structs.ServiceKindMeshGateway,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "foo"},
			}
			r2 := ConnectCALeafRequest{
				Kind:           structs.ServiceKindMeshGateway,
				EnterpriseMeta: acl.EnterpriseMeta{Partition: "bar"},
			}
			require.NotEqual(t, key(r1), key(r2))
		})
	})
}
