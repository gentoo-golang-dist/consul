//go:build consulent
// +build consulent

package consul

import (
	"errors"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
)

const (
	ACLMSPRestrictedCause           = "Operation is not allowed in managed Consul clusters."
	ACLBootstrapMSPDisabledErrorMsg = "Direct ACL bootstrapping is disabled in managed Consul clusters. ACLs can be bootstrapped through your Consul provider."
)

var (
	ACLMSPRestrictedError        = acl.PermissionDeniedError{Cause: ACLMSPRestrictedCause}
	ACLBootstrapMSPDisabledError = errors.New(ACLBootstrapMSPDisabledErrorMsg)
)

func (s *Server) ResolveEnterpriseNamespace(entMeta *acl.EnterpriseMeta) (bool, *pbnamespace.Namespace, error) {
	name := entMeta.NamespaceOrDefault()
	q := state.Query{Value: name, EnterpriseMeta: *entMeta}

	index, ns, err := s.fsm.State().NamespaceRead(nil, q)
	if err != nil {
		return true, nil, err
	} else if ns != nil {
		if !ns.IsActive() {
			return true, nil, acl.ErrNotFound
		}
		return true, ns, nil
	}

	// If the max index of the namespaces table is non-zero then we have replicated some namespaces.
	// Until then we may need to allow remote resolution.
	err = NamespaceNotFoundError{Name: name, Partition: entMeta.PartitionOrDefault()}
	return s.InPrimaryDatacenter() || index > 0, nil, err

}

// validateEnterpriseToken ensures that if an MSP token is configured, it must be utilized in this endpoint
func (s *Server) validateEnterpriseToken(identity structs.ACLIdentity) error {
	if !s.ACLResolver.ACLsEnabled() {
		return nil
	}

	if len(s.tokens.ServiceProviderTokens()) >= 1 {
		// If the token did not resolve to an identity, we know an MSP token was not used
		if identity == nil {
			return ACLMSPRestrictedError
		}

		if !structs.IsMSPTokenIdentity(identity) {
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

func (s *Server) enterpriseAuthMethodTypeValidation(authMethodType string) error {
	if authMethodType != "oidc" {
		return nil
	}

	// For OSS call sites we won't include a comment, but you should assume:
	//
	// - Strict enforcement for write request - if not licensed the request will be denied
	// - Only warn for expiration of a read request
	return s.licenseManager.FeatureCheck(license.FeatureSSO, false, true)
}
