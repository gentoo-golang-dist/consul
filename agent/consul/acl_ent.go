//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"strings"
	"time"

	metrics "github.com/armon/go-metrics"
	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbcommon"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/consul/sentinel"
)

func (s *Server) replicationEnterpriseMeta() *structs.EnterpriseMeta {
	if s.DatacenterSupportsNamespaces() {
		return structs.ReplicationEnterpriseMeta()
	} else {
		return structs.DefaultEnterpriseMetaInDefaultPartition()
	}
}

type NamespaceNotFoundError struct {
	Name      string
	Partition string
}

func (e NamespaceNotFoundError) Error() string {
	return fmt.Sprintf("Namespace %q does not exist in partition %q", e.Name, e.Partition)
}

func IsNamespaceNotFoundError(err error) bool {
	_, ok := err.(NamespaceNotFoundError)
	return ok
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
	ResolveEnterpriseNamespace(*structs.EnterpriseMeta) (bool, *pbnamespace.Namespace, error)
	DatacenterSupportsNamespaces() bool
	// TODO(partitions): do we need another conditional here for partition support?
}

// partitionInfo is a delegate used by the ACL system to retrieve information about exported
// partitions when authorizing requests.
type partitionInfo struct {
	stateFunc func() *state.Store
}

// ExportsForPartition looks up the config entry for the target partition and returns the list of
// consuming partitions for the target service. If anyService is true, then all consuming partitions
// are returned.
func (p *partitionInfo) ExportsForPartition(partition string) acl.ExportedServices {
	entMeta := structs.DefaultEnterpriseMetaInPartition(partition)
	_, conf, err := p.stateFunc().ConfigEntry(nil, structs.ExportedServices, partition, entMeta)
	if err != nil || conf == nil {
		return acl.ExportedServices{}
	}
	exports := conf.(*structs.ExportedServicesConfigEntry)

	// sidecarMappings will hold a list of all services registered as connect sidecars
	// for each exported namespace/service combination
	sidecarMappings := make(map[string]map[string]map[string]struct{})
	for _, exportedService := range exports.Services {
		if _, ok := sidecarMappings[exportedService.Namespace]; !ok {
			sidecarMappings[exportedService.Namespace] = make(map[string]map[string]struct{})
		}

		entMeta := structs.NewEnterpriseMetaWithPartition(partition, exportedService.Namespace)
		_, nodes, err := p.stateFunc().ConnectServiceNodes(nil, exportedService.Name, &entMeta)
		if err != nil {
			return acl.ExportedServices{}
		}

		for _, sn := range nodes {
			if _, ok := sidecarMappings[exportedService.Namespace][exportedService.Name]; !ok {
				sidecarMappings[exportedService.Namespace][exportedService.Name] = make(map[string]struct{})
			}
			if sn.ServiceName != exportedService.Name {
				sidecarMappings[exportedService.Namespace][exportedService.Name][sn.ServiceName] = struct{}{}
			}
		}
	}

	// Copy the list of consumers to any service that is a connect destination for another service
	consumers := exports.ToMap()
	for namespace, services := range consumers {
		for service, consumerList := range services {
			if sidecars, ok := sidecarMappings[namespace][service]; ok {
				for sidecar := range sidecars {
					consumers[namespace][sidecar] = consumerList
				}
			}
		}
	}

	return acl.ExportedServices{Data: consumers}
}

func serverPartitionInfo(s *Server) acl.ExportFetcher {
	return &partitionInfo{stateFunc: func() *state.Store {
		return s.FSM().State()
	}}
}

func newACLConfig(p acl.ExportFetcher, logger hclog.Logger) *acl.Config {
	return &acl.Config{
		WildcardName: structs.WildcardSpecifier,
		EnterpriseConfig: acl.EnterpriseConfig{
			DefaultNamespaceName:  pbnamespace.DefaultName,
			WildcardNamespaceName: pbnamespace.WildcardName,
			DefaultPartitionName:  pbpartition.DefaultName,
			Sentinel:              sentinel.New(logger),
			ExportFetcher:         p,
		},
	}
}

func namespaceIdentityID(namespace, partition string) string {
	return fmt.Sprintf("namespace:%s/%s", partition, namespace)
}

type namespaceACLIdentity struct {
	Namespace *pbnamespace.Namespace
	Token     string
}

func (n *namespaceACLIdentity) ID() string {
	return namespaceIdentityID(n.Namespace.Name, n.Namespace.Partition)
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

func (n *namespaceACLIdentity) ServiceIdentityList() []*structs.ACLServiceIdentity {
	return nil
}

func (n *namespaceACLIdentity) NodeIdentityList() []*structs.ACLNodeIdentity {
	return nil
}

func (n *namespaceACLIdentity) IsExpired(asOf time.Time) bool {
	return false
}

func (n *namespaceACLIdentity) IsLocal() bool {
	return false
}

func (n *namespaceACLIdentity) EnterpriseMetadata() *structs.EnterpriseMeta {
	return &structs.EnterpriseMeta{Partition: n.Namespace.Partition, Namespace: n.Namespace.Name}
}

// serviceProviderACLIdentity is a synthetic identity used to assert against its ID
type serviceProviderACLIdentity struct {
	accessor string
	token    string
}

func (n *serviceProviderACLIdentity) ID() string {
	return string(structs.ACLTokenServiceProvider) + ":" + n.accessor
}

func (n *serviceProviderACLIdentity) SecretToken() string {
	return n.token
}

func (n *serviceProviderACLIdentity) PolicyIDs() []string {
	return nil
}

func (n *serviceProviderACLIdentity) RoleIDs() []string {
	return nil
}

func (n *serviceProviderACLIdentity) ServiceIdentityList() []*structs.ACLServiceIdentity {
	return nil
}

func (n *serviceProviderACLIdentity) NodeIdentityList() []*structs.ACLNodeIdentity {
	return nil
}

func (n *serviceProviderACLIdentity) IsExpired(asOf time.Time) bool {
	return false
}

func (n *serviceProviderACLIdentity) IsLocal() bool {
	return false
}

func (n *serviceProviderACLIdentity) EnterpriseMetadata() *structs.EnterpriseMeta {
	// TODO(partitions,acls): does this need to know about partition?
	return structs.DefaultEnterpriseMetaInDefaultPartition()
}

func (r *ACLResolver) resolveEnterpriseIdentityAndRoles(identity structs.ACLIdentity) (structs.ACLIdentity, structs.ACLRoles, error) {
	var lastErr error

	// TODO(partitions): do we need another conditional check here for partition support?
	if !r.delegate.DatacenterSupportsNamespaces() {
		return nil, nil, nil
	}

	// Exempt the anonymous token from using the namespace defaults.
	if identity.ID() == structs.ACLTokenAnonymousID {
		return nil, nil, nil
	}

	meta := identity.EnterpriseMetadata()

	for i := 0; i < tokenPolicyResolutionMaxRetries; i++ {
		// Resolve the token to an ACLIdentity
		identity, err := r.resolveNamespaceIdentityWithToken(meta, identity.SecretToken())
		if err != nil {
			if IsNamespaceRPCMissingError(err) {
				// if the upstream doesn't support namespaces then not having a namespace is a not a problem
				return nil, nil, nil
			} else if IsNamespaceNotFoundError(err) && meta.NamespaceOrDefault() == pbnamespace.DefaultName {
				// the default namespace always implicitly exists
				return nil, nil, nil
			}
			return nil, nil, err
		} else if identity == nil {
			// this shouldn't be possible as we should get a NamespaceNotFound or another ACL error
			// in the cases where the Namespace would have been nil, regardless - fail closed
			return nil, nil, acl.ErrNotFound
		}

		roles, err := r.resolveRolesForIdentity(identity)
		if err == nil {
			return identity, roles, nil
		}

		lastErr = err

		if tokenErr, ok := err.(*policyOrRoleTokenError); ok {
			if acl.IsErrNotFound(err) && tokenErr.token == identity.SecretToken() {
				// token was deleted while resolving policies
				return nil, nil, acl.ErrNotFound
			}
			// other types of policyOrRoleTokenErrors should cause retrying the namespace resolution process
		} else {
			return nil, nil, err
		}
	}

	return nil, nil, lastErr
}

func (r *ACLResolver) resolveEnterpriseIdentityAndPolicies(identity structs.ACLIdentity) (structs.ACLIdentity, structs.ACLPolicies, error) {
	var lastErr error

	if !r.delegate.DatacenterSupportsNamespaces() {
		return nil, nil, nil
	}

	// Exempt the anonymous token from using the namespace defaults.
	if identity.ID() == structs.ACLTokenAnonymousID {
		return nil, nil, nil
	}

	meta := identity.EnterpriseMetadata()

	for i := 0; i < tokenPolicyResolutionMaxRetries; i++ {
		// Resolve the token to an ACLIdentity
		identity, err := r.resolveNamespaceIdentityWithToken(meta, identity.SecretToken())
		if err != nil {
			if IsNamespaceRPCMissingError(err) {
				// if the upstream doesn't support namespaces then not having a namespace is a not a problem
				return nil, nil, nil
			} else if IsNamespaceNotFoundError(err) && meta.NamespaceOrDefault() == pbnamespace.DefaultName {
				// the default namespace always implicitly exists
				return nil, nil, nil
			}
			return nil, nil, err
		} else if identity == nil {
			// this shouldn't be possible as we should get a NamespaceNotFound or another ACL error
			// in the cases where the Namespace would have been nil, regardless - fail closed
			return nil, nil, acl.ErrNotFound
		}

		policies, err := r.resolvePoliciesForIdentity(identity)
		if err == nil {
			return identity, policies, nil
		}

		lastErr = err

		if tokenErr, ok := err.(*policyOrRoleTokenError); ok {
			if acl.IsErrNotFound(err) && tokenErr.token == identity.SecretToken() {
				// token was deleted while resolving policies
				return nil, nil, acl.ErrNotFound
			}
			// other types of policyOrRoleTokenErrors should cause retrying the namespace resolution process
		} else {
			return nil, nil, err
		}
	}

	return nil, nil, lastErr
}

func (r *ACLResolver) resolveEnterpriseDefaultsForIdentity(identity structs.ACLIdentity) (acl.Authorizer, error) {
	_, policies, err := r.resolveEnterpriseIdentityAndPolicies(identity)
	if err != nil {
		return nil, err
	}

	if len(policies) > 0 {
		return policies.Compile(r.cache, r.aclConf)
	}
	return nil, nil
}

func cachedNamespaceOrNotFound(nsName string, partition string, cached *structs.IdentityCacheEntry) (structs.ACLIdentity, error) {
	if cached.Identity != nil {
		return cached.Identity, nil
	}

	return nil, NamespaceNotFoundError{Name: nsName, Partition: partition}
}

func (r *ACLResolver) resolveNamespaceIdentityWithToken(entMeta *structs.EnterpriseMeta, token string) (structs.ACLIdentity, error) {
	namespace := entMeta.NamespaceOrDefault()
	partition := entMeta.PartitionOrDefault()

	if done, ns, err := r.delegate.ResolveEnterpriseNamespace(entMeta); done {
		if err != nil {
			return nil, err
		}

		return &namespaceACLIdentity{
			Namespace: ns,
			Token:     token,
		}, nil
	}

	// Check the cache before making any RPC requests
	id := namespaceIdentityID(namespace, entMeta.PartitionOrDefault())
	cacheEntry := r.cache.GetIdentity(id)

	// The namespace is treated like an Identity so we are reusing the token ttl - also enterprise
	// only configurations would be very not fun to implement. Maybe at some point we should rename
	// this configuration to ACLIdentityTTL
	if r.config.ACLTokenTTL > 0 && cacheEntry != nil && cacheEntry.Age() <= r.config.ACLTokenTTL {
		metrics.IncrCounter([]string{"acl", "namespace", "cache_hit"}, 1)
		return cachedNamespaceOrNotFound(namespace, partition, cacheEntry)
	}

	metrics.IncrCounter([]string{"acl", "namespace", "cache_miss"}, 1)

	// Background a RPC request and wait on it if we must
	waitChan := r.identityGroup.DoChan(id, func() (interface{}, error) {
		identity, err := r.fetchAndCacheNamespaceIdentity(entMeta, token, cacheEntry)
		return identity, err
	})

	waitForResult := cacheEntry == nil || r.config.ACLDownPolicy != "async-cache"
	if !waitForResult {
		// waitForResult being false requires the cacheEntry to not be nil
		return cachedNamespaceOrNotFound(namespace, partition, cacheEntry)
	}

	// block on the read here, this is why we don't need chan buffering
	res := <-waitChan

	var identity structs.ACLIdentity
	if res.Val != nil { // avoid a nil-not-nil bug
		identity = res.Val.(structs.ACLIdentity)
	}

	if res.Err != nil && !acl.IsErrNotFound(res.Err) && !IsNamespaceNotFoundError(res.Err) {
		return identity, ACLRemoteError{Err: res.Err}
	}
	return identity, res.Err
}

func (r *ACLResolver) fetchAndCacheNamespaceIdentity(entMeta *structs.EnterpriseMeta, token string, cached *structs.IdentityCacheEntry) (structs.ACLIdentity, error) {
	var (
		namespace = entMeta.NamespaceOrDefault()
		partition = entMeta.PartitionOrDefault()
		id        = namespaceIdentityID(namespace, partition)
	)
	req := pbnamespace.NamespaceReadRequest{
		Name:             namespace,
		Partition:        partition,
		TargetDatacenter: pbcommon.TargetDatacenter{Datacenter: r.delegate.ACLDatacenter()},
		QueryOptions:     pbcommon.QueryOptions{Token: token},
	}

	var resp pbnamespace.NamespaceResponse
	err := r.delegate.RPC("Namespace.Read", &req, &resp)
	if err == nil {
		if resp.Namespace == nil || (resp.Namespace.DeletedAt != nil && !resp.Namespace.DeletedAt.IsZero()) {
			r.cache.PutIdentity(id, nil)
			return nil, NamespaceNotFoundError{Name: namespace, Partition: partition}
		} else {
			identity := &namespaceACLIdentity{
				Namespace: resp.Namespace,
				Token:     token,
			}

			r.cache.PutIdentity(id, identity)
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
		r.cache.PutIdentity(id, nil)
		return nil, &NamespaceRPCMissingError{Err: err}
	}

	// some other RPC error
	if cached != nil && (r.config.ACLDownPolicy == "extend-cache" || r.config.ACLDownPolicy == "async-cache") {
		// extend the cache
		r.cache.PutIdentity(id, cached.Identity)
		return cachedNamespaceOrNotFound(namespace, partition, cached)
	}

	r.cache.PutIdentity(id, nil)
	return nil, err
}

// resolveLocallyManagedEnterpriseToken will resolve a managed service provider token to an identity and authorizer
func (r *ACLResolver) resolveLocallyManagedEnterpriseToken(token string) (structs.ACLIdentity, acl.Authorizer, bool) {
	// Managed service provider token is only stored in each server's token store
	if len(r.tokens.ServiceProviderTokens()) >= 1 {
		if spToken := r.tokens.GetServiceProviderToken(token); spToken != nil {
			identity := structs.NewMSPTokenIdentity(spToken.AccessorID, spToken.SecretID)

			// MSP token requires an authorizer that allows everything
			return identity, acl.ManageAll(), true
		}
	}
	return nil, nil, false
}

func setEnterpriseConf(entMeta *structs.EnterpriseMeta, conf *acl.Config) {
	conf.LocalPartition = entMeta.PartitionOrDefault()
}
