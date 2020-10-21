// +build consulent

package pbcommon

import "github.com/hashicorp/consul/acl"

var DefaultEnterpriseMeta = EnterpriseMeta{Namespace: acl.DefaultNamespaceName}
