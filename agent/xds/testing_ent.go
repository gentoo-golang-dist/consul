// +build consulent

package xds

import (
	envoyauth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v2"
	"github.com/mitchellh/go-testing-interface"

	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/structs"
)

// TestCheckRequest creates an envoyauth.CheckRequest with the source and
// destination service names.
func TestCheckRequest_Enterprise(t testing.T, source, dest structs.ServiceID) *envoyauth.CheckRequest {
	return &envoyauth.CheckRequest{
		Attributes: &envoyauth.AttributeContext{
			Source:      makeAttributeContextPeer_Enterprise(t, source),
			Destination: makeAttributeContextPeer_Enterprise(t, dest),
		},
	}
}

func makeAttributeContextPeer_Enterprise(t testing.T, svc structs.ServiceID) *envoyauth.AttributeContext_Peer {
	spiffeID := connect.SpiffeIDService{
		Host:       connect.TestClusterID + ".consul",
		Namespace:  svc.NamespaceOrDefault(),
		Datacenter: "dc1",
		Service:    svc.ID,
	}
	return &envoyauth.AttributeContext_Peer{
		// We don't care about IP for now might later though
		Address: makeAddressPtr("10.0.0.1", 1234),
		// Note we don't set Service since that is an advisory only mechanism in
		// Envoy triggered by self-declared headers. We rely on the actual TLS Peer
		// identity.
		Principal: spiffeID.URI().String(),
	}
}
