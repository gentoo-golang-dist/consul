//go:build consulent
// +build consulent

package proxycfgglue

import (
	"github.com/hashicorp/consul/agent/cache"
	cachetype "github.com/hashicorp/consul/agent/cache-types"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
)

// CacheExportingPartitions satisfies the proxycfg.ExportingPartitions interface
// by sourcing data from the agent cache.
func CacheExportingPartitions(c *cache.Cache) proxycfg.ExportingPartitions {
	return &cacheProxyDataSource[*structs.ServiceSpecificRequest]{c, cachetype.ExportingPartitionsName}
}
