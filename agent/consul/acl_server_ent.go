// +build consulent

package consul

import (
	"errors"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

const (
	ACLMSPRestrictedCause           = "Operation is not allowed in managed Consul clusters."
	ACLBootstrapMSPDisabledErrorMsg = "Direct ACL bootstrapping is disabled in managed Consul clusters. ACLs can be bootstrapped through your Consul provider."
)

var (
	ACLMSPRestrictedError        = acl.PermissionDeniedError{Cause: ACLMSPRestrictedCause}
	ACLBootstrapMSPDisabledError = errors.New(ACLBootstrapMSPDisabledErrorMsg)
)

func (s *Server) ResolveEnterpriseNamespace(nsName string) (bool, *pbnamespace.Namespace, error) {
	// todo(partitions): update for partitions when incorporating ACLs
	q := state.Query{Value: nsName}
	index, ns, err := s.fsm.State().NamespaceRead(nil, q)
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
			return ACLMSPRestrictedError
		}

		if !strings.HasPrefix(identity.ID(), string(structs.ACLTokenServiceProvider)) {
			return ACLMSPRestrictedError
		}
	}
	return nil
}

// aclBootstrapAllowed returns whether the server's configuration would allow ACL bootstrapping
//
// This endpoint does not take into account whether bootstrapping has been performed previously
// nor the bootstrap reset file.
func (s *Server) aclBootstrapAllowed() error {
	if s.config.ACLMSPDisableBootstrap && len(s.tokens.ServiceProviderTokens()) >= 1 {
		return ACLBootstrapMSPDisabledError
	}

	return nil
}
