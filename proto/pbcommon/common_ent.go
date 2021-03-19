// +build consulent

package pbcommon

import "github.com/hashicorp/consul/acl"

var DefaultEnterpriseMeta = EnterpriseMeta{Tenant: acl.DefaultTenantName, Namespace: acl.DefaultNamespaceName}
