// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigEntryQuery_CacheKey_NamespacedServices(t *testing.T) {
	fooWeb := ConfigEntryQuery{
		Kind:           ServiceDefaults,
		Name:           "web",
		Datacenter:     "dc1",
		EnterpriseMeta: EnterpriseMeta{Namespace: "foo"},
	}

	barWeb := ConfigEntryQuery{
		Kind:           ServiceDefaults,
		Name:           "web",
		Datacenter:     "dc1",
		EnterpriseMeta: EnterpriseMeta{Namespace: "bar"},
	}

	fooWebInfo := fooWeb.CacheInfo()
	barWebInfo := barWeb.CacheInfo()

	require.NotEqual(t, fooWebInfo.Key, barWebInfo.Key)
}
