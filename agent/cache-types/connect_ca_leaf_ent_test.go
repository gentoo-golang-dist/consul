//go:build consulent
// +build consulent

package cachetype

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

func TestCacheKey_NamespacedServices(t *testing.T) {
	fooWeb := ConnectCALeafRequest{
		Token:          "01a51dc9-c4dd-42e5-adfe-8a9cb4df3465",
		Datacenter:     "dc1",
		Service:        "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "foo"},
	}

	barWeb := ConnectCALeafRequest{
		Token:          "01a51dc9-c4dd-42e5-adfe-8a9cb4df3465",
		Datacenter:     "dc1",
		Service:        "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "bar"},
	}

	fooWebInfo := fooWeb.CacheInfo()
	barWebInfo := barWeb.CacheInfo()

	require.NotEqual(t, fooWebInfo.Key, barWebInfo.Key)
}
