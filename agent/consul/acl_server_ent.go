// +build consulent

package consul

import (
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
)

func (s *Server) ResolveEnterpriseNamespace(nsName string) (bool, *agentpb.Namespace, error) {
	index, ns, err := s.fsm.State().NamespaceRead(nil, nsName)
	if err != nil {
		return true, nil, err
	} else if ns != nil {
		if ns.DeletedAt != nil && !ns.DeletedAt.IsZero() {
			return true, nil, acl.ErrNotFound
		}
		return true, ns, nil
	}

	// If the max index of the namespaces table is non-zero then we have replicated some namespaces.
	// Until then we may need to allow remote resolution.
	return s.InACLDatacenter() || index > 0, nil, NamespaceNotFoundError{Name: nsName}
}

// This resolver skips the typical token resolution if MSP tokens are active
func (s *Server) ResolveEntTokenToIdentityAndAuthorizer(token string) (structs.ACLIdentity, acl.Authorizer) {
	// Managed service provider token is only stored in each server's token store
	if len(s.tokens.ServiceProviderTokens()) >= 1 {
		if spToken := s.tokens.GetServiceProviderToken(token); spToken != nil {
			identity := serviceProviderACLIdentity{
				accessor: spToken.AccessorID,
				token:    spToken.SecretID,
			}

			// MSP token requires an authorizer that allows everything
			return &identity, acl.ManageAll()
		}
	}
	return nil, nil
}

// validateEnterpriseToken ensures that if an MSP token is configured, it must be utilized in this endpoint
func (s *Server) validateEnterpriseToken(identity structs.ACLIdentity) error {
	if !s.acls.ACLsEnabled() {
		return nil
	}

	if len(s.tokens.ServiceProviderTokens()) >= 1 {
		// If the token did not resolve to an identity, we know an MSP token was not used
		if identity == nil {
			return acl.ErrPermissionDenied
		}

		if !strings.HasPrefix(identity.ID(), string(structs.ACLTokenServiceProvider)) {
			return acl.ErrPermissionDenied
		}
	}
	return nil
}

// updateSegmentACLAdvertisements updates the acl mode advertisement
// for each network segment's Serf.
func (s *Server) updateSegmentACLAdvertisements() {
	for _, segment := range s.segmentLAN {
		lib.UpdateSerfTag(segment, "acls", string(structs.ACLModeEnabled))
	}
}
