//go:build consulent
// +build consulent

package pbcommon

import "github.com/hashicorp/consul/acl"

var DefaultEnterpriseMeta = EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: acl.DefaultNamespaceName}
