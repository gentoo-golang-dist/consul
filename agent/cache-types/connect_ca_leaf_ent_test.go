//go:build consulent
// +build consulent

package cachetype

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestCacheKey_NamespacedServices(t *testing.T) {
	fooWeb := ConnectCALeafRequest{
		Token:          "01a51dc9-c4dd-42e5-adfe-8a9cb4df3465",
		Datacenter:     "dc1",
		Service:        "web",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "foo"},
	}

	barWeb := ConnectCALeafRequest{
		Token:          "01a51dc9-c4dd-42e5-adfe-8a9cb4df3465",
		Datacenter:     "dc1",
		Service:        "web",
		EnterpriseMeta: acl.EnterpriseMeta{Namespace: "bar"},
	}

	fooWebInfo := fooWeb.CacheInfo()
	barWebInfo := barWeb.CacheInfo()

	require.NotEqual(t, fooWebInfo.Key, barWebInfo.Key)
}
