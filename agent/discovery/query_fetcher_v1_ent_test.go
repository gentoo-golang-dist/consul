//go:build consulent

package discovery

import "github.com/hashicorp/consul/acl"

// defaultEntMeta is the default enterprise meta used for testing.
var defaultEntMeta = acl.EnterpriseMeta{
	Namespace: "test-ns",
	Partition: "test-partition",
}
