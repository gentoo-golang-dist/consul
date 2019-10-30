// +build consulent

package consul

import (
	"fmt"
	"log"
	"strings"
	"time"

	metrics "github.com/armon/go-metrics"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sentinel"
)

func (s *Server) fillReplicationEnterpriseMeta(entMeta *structs.EnterpriseMeta) {
	// TODO (namespaces) - ensure all servers in local DC support namespaces prior to
	// replicating any data from a non-default namespace - in particular we should
	// only replicate data from the default namespace or we could just not set a namespace
	// at all
	entMeta.Namespace = agentpb.NamespaceWildcardName
}

type NamespaceRPCMissingError struct {
	Err error
}

func (e NamespaceRPCMissingError) Error() string {
	return fmt.Sprintf("Namespaces are not supported by the upstream server: %v", e.Err)
}

func IsNamespaceRPCMissingError(err error) bool {
	_, ok := err.(NamespaceRPCMissingError)
	return ok
}

// EnterpriseACLResolverDelegate stub
type EnterpriseACLResolverDelegate interface {
	ResolveEnterpriseNamespace(name string) (bool, *agentpb.Namespace, error)
}

func newEnterpriseACLConfig(logger *log.Logger) *acl.EnterpriseACLConfig {
	return &acl.EnterpriseACLConfig{
		DefaultNamespaceName:  agentpb.NamespaceDefaultName,
		WildcardNamespaceName: agentpb.NamespaceWildcardName,
		Sentinel:              sentinel.New(logger),
	}
}

func namespaceIdentityID(name string) string {
	return "namespace:" + name
}

type namespaceACLIdentity struct {
	Namespace *agentpb.Namespace
	Token     string
}

func (n *namespaceACLIdentity) ID() string {
	return namespaceIdentityID(n.Namespace.Name)
}

func (n *namespaceACLIdentity) SecretToken() string {
	return n.Token
}

func (n *namespaceACLIdentity) PolicyIDs() []string {
	if n.Namespace.ACLs == nil || len(n.Namespace.ACLs.PolicyDefaults) == 0 {
		return nil
	}

	ids := make([]string, 0, len(n.Namespace.ACLs.PolicyDefaults))
	for _, link := range n.Namespace.ACLs.PolicyDefaults {
		ids = append(ids, link.ID)
	}
	return ids
}

func (n *namespaceACLIdentity) RoleIDs() []string {
	if n.Namespace.ACLs == nil || len(n.Namespace.ACLs.RoleDefaults) == 0 {
		return nil
	}

	ids := make([]string, 0, len(n.Namespace.ACLs.RoleDefaults))
	for _, link := range n.Namespace.ACLs.RoleDefaults {
		ids = append(ids, link.ID)
	}
	return ids
}

func (n *namespaceACLIdentity) EmbeddedPolicy() *structs.ACLPolicy {
	return nil
}

func (n *namespaceACLIdentity) ServiceIdentityList() []*structs.ACLServiceIdentity {
	return nil
}

func (n *namespaceACLIdentity) IsExpired(asOf time.Time) bool {
	return false
}

func (n *namespaceACLIdentity) EnterpriseMetadata() *structs.EnterpriseMeta {
	return &structs.EnterpriseMeta{Namespace: n.Namespace.Name}
}

func (r *ACLResolver) resolveEnterpriseDefaultsForIdentity(identity structs.ACLIdentity) (acl.Authorizer, error) {
	var lastErr error

	meta := identity.EnterpriseMetadata()

	for i := 0; i < tokenPolicyResolutionMaxRetries; i++ {
		// Resolve the token to an ACLIdentity
		identity, err := r.resolveIdentityFromNamespaceWithToken(meta.NamespaceOrDefault(), identity.SecretToken())
		if err != nil {
			return nil, err
		} else if identity == nil {
			if IsNamespaceRPCMissingError(err) {
				// if the upstream doesn't support namespaces then not having a namespace is a not a problem
				return nil, nil
			}
			// namespace must have been deleted
			return nil, acl.ErrNotFound
		}

		policies, err := r.resolvePoliciesForIdentity(identity)
		if err == nil {
			if len(policies) > 0 {
				return policies.Compile(r.cache, r.entConf)
			}
			return nil, nil
		}
		lastErr = err

		if tokenErr, ok := err.(*policyOrRoleTokenError); ok {
			if acl.IsErrNotFound(err) && tokenErr.token == identity.SecretToken() {
				// token was deleted while resolving policies
				return nil, acl.ErrNotFound
			}

			// other types of policyOrRoleTokenErrors should cause retrying the namespace resolution process
		} else {
			return nil, err
		}
	}

	return nil, lastErr
}

func (r *ACLResolver) resolveIdentityFromNamespaceWithToken(nsName string, token string) (structs.ACLIdentity, error) {
	if done, ns, err := r.delegate.ResolveEnterpriseNamespace(nsName); done {
		if err != nil {
			return nil, err
		}

		return &namespaceACLIdentity{
			Namespace: ns,
			Token:     token,
		}, nil
	}

	nsID := namespaceIdentityID(nsName)
	// Check the cache before making any RPC requests
	cacheEntry := r.cache.GetIdentity(nsID)
	// The namespace is treated like an Identity so we are reusing the token ttl - also enterprise
	// only configurations would be very not fun to implement. Maybe at some point we should rename
	// this configuration to ACLIdentityTTL
	if cacheEntry != nil && cacheEntry.Age() <= r.config.ACLTokenTTL {
		metrics.IncrCounter([]string{"acl", "namespace", "cache_hit"}, 1)
		return cacheEntry.Identity, nil
	}

	metrics.IncrCounter([]string{"acl", "namespace", "cache_miss"}, 1)

	// Background a RPC request and wait on it if we must
	waitChan := r.identityGroup.DoChan(nsID, func() (interface{}, error) {
		identity, err := r.fetchAndCacheIdentityFromNamespace(nsName, token, cacheEntry)
		return identity, err
	})

	waitForResult := cacheEntry == nil || r.config.ACLDownPolicy != "async-cache"
	if !waitForResult {
		// waitForResult being false requires the cacheEntry to not be nil
		return cacheEntry.Identity, nil
	}

	// block on the read here, this is why we don't need chan buffering
	res := <-waitChan

	var identity structs.ACLIdentity
	if res.Val != nil { // avoid a nil-not-nil bug
		identity = res.Val.(structs.ACLIdentity)
	}

	if res.Err != nil && !acl.IsErrNotFound(res.Err) {
		return identity, ACLRemoteError{Err: res.Err}
	}
	return identity, res.Err
}

func (r *ACLResolver) fetchAndCacheIdentityFromNamespace(nsName string, token string, cached *structs.IdentityCacheEntry) (structs.ACLIdentity, error) {
	nsID := namespaceIdentityID(nsName)

	req := agentpb.NamespaceReadRequest{
		Name:             nsName,
		TargetDatacenter: agentpb.TargetDatacenter{Datacenter: r.delegate.ACLDatacenter(false)},
		QueryOptions:     agentpb.QueryOptions{Token: token},
	}

	var resp agentpb.NamespaceResponse
	err := r.delegate.RPC("Namespace.Read", &req, &resp)
	if err == nil {
		if resp.Namespace == nil || (resp.Namespace.DeletedAt != nil && !resp.Namespace.DeletedAt.IsZero()) {
			r.cache.PutIdentity(nsID, nil)
			return nil, acl.ErrNotFound
		} else {
			identity := &namespaceACLIdentity{
				Namespace: resp.Namespace,
				Token:     token,
			}

			r.cache.PutIdentity(nsID, identity)
			return identity, nil
		}
	}

	if acl.IsErrNotFound(err) {
		// the token just got deleted but maybe not the namespace - invalidate any cache for the whole token
		r.cache.PutIdentity(token, nil)
		return nil, acl.ErrNotFound
	}

	if errMsg := err.Error(); strings.Contains(errMsg, "rpc: can't find service") || strings.Contains(errMsg, "rpc: can't find method") {
		// the server we are asking doesn't support namespaces for whatever reason, we return no error but no identity.
		r.cache.PutIdentity(nsID, nil)
		return nil, &NamespaceRPCMissingError{Err: err}
	}

	// some other RPC error
	if cached != nil && (r.config.ACLDownPolicy == "extend-cache" || r.config.ACLDownPolicy == "async-cache") {
		// extend the cache
		r.cache.PutIdentity(nsID, cached.Identity)
		return cached.Identity, nil
	}

	r.cache.PutIdentity(nsID, nil)
	return nil, err
}
