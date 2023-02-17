//go:build consulent
// +build consulent

package configentry

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

// Normalize the EnterpriseMeta fields. This method is required so that
// ConfigEntryKindName can be used as a key in a map.
//
// NOTE: this method takes precedence over the embedded
// EnterpriseMeta.Normalize method.
func (c *KindName) Normalize() {
	c.EnterpriseMeta.Normalize()
	if c.Kind == structs.ProxyDefaults {
		c.EnterpriseMeta.Namespace = pbnamespace.DefaultName
	}
}
