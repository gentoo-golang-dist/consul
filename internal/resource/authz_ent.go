//go:build consulent
// +build consulent

package resource

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

// AuthorizerContext builds an ACL AuthorizerContext for the given tenancy.
func AuthorizerContext(t *pbresource.Tenancy) *acl.AuthorizerContext {
	return &acl.AuthorizerContext{
		Peer:      peerNameV2ToV1(t.PeerName),
		Partition: t.Partition,
		Namespace: t.Namespace,
	}
}
