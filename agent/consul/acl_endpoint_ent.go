//go:build consulent
// +build consulent

package consul

import (
	"context"
	"errors"
	"fmt"
	"time"

	metrics "github.com/armon/go-metrics"
	"github.com/hashicorp/go-bexpr"
	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/consul/authmethod/ssoauth"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/dns"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib/template"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func (a *ACL) tokenUpsertValidateEnterprise(token *structs.ACLToken, existing *structs.ACLToken) error {
	state := a.srv.fsm.State()

	for _, svcid := range token.ServiceIdentities {
		// partitions can be only in primary datacenter.
		if !structs.PartitionIsAllowedInDatacenter(token.EnterpriseMeta, svcid.Datacenters, a.srv.config.PrimaryDatacenter) {
			return fmt.Errorf("Service identity %q is in a non-default partition, which is only supported in the primary datacenter", svcid.ServiceName)
		}
	}
	for _, nodeid := range token.NodeIdentities {
		if !structs.PartitionIsAllowedInDatacenter(token.EnterpriseMeta, []string{nodeid.Datacenter}, a.srv.config.PrimaryDatacenter) {
			return fmt.Errorf("Node identity %q is in a non-default partition, which is only supported in the primary datacenter", nodeid.NodeName)
		}
	}

	return state.ACLTokenUpsertValidateEnterprise(token, existing)
}

func (a *ACL) policyUpsertValidateEnterprise(policy *structs.ACLPolicy, existing *structs.ACLPolicy) error {
	state := a.srv.fsm.State()

	// enforce partitions only in primary datacenter.
	if !structs.PartitionIsAllowedInDatacenter(policy.EnterpriseMeta, policy.Datacenters, a.srv.config.PrimaryDatacenter) {
		return fmt.Errorf("Invalid Policy: only primary datacenter can have non-default partition")
	}

	return state.ACLPolicyUpsertValidateEnterprise(policy, existing)
}

func (a *ACL) roleUpsertValidateEnterprise(role *structs.ACLRole, existing *structs.ACLRole) error {
	state := a.srv.fsm.State()

	for _, svcid := range role.ServiceIdentities {
		// partitions can be only in primary datacenter.
		if !structs.PartitionIsAllowedInDatacenter(role.EnterpriseMeta, svcid.Datacenters, a.srv.config.PrimaryDatacenter) {
			return fmt.Errorf("Service identity %q is in a non-default partition, which is only supported in the primary datacenter", svcid.ServiceName)
		}
	}
	for _, nodeid := range role.NodeIdentities {
		if !structs.PartitionIsAllowedInDatacenter(role.EnterpriseMeta, []string{nodeid.Datacenter}, a.srv.config.PrimaryDatacenter) {
			return fmt.Errorf("Node identity %q is in a non-default partition, which is only supported in the primary datacenter", nodeid.NodeName)
		}
	}

	return state.ACLRoleUpsertValidateEnterprise(role, existing)
}

// OIDCAuthURL requests an authorization URL to start an OIDC login flow.
func (a *ACL) OIDCAuthURL(args *structs.ACLOIDCAuthURLRequest, reply *structs.ACLOIDCAuthURLResponse) error {
	// Strict enforcement for write requests - if not licensed then the request will be denied
	if err := a.srv.licenseManager.FeatureCheck(license.FeatureSSO, false, true); err != nil {
		return err
	}

	if err := a.aclPreCheck(); err != nil {
		return err
	}

	if !a.srv.LocalTokensEnabled() {
		return errAuthMethodsRequireTokenReplication
	}

	if args.Auth == nil {
		return fmt.Errorf("Invalid OIDC AuthURL request: Missing auth parameters")
	}

	auth := args.Auth
	auth.EnterpriseMeta.Normalize()

	if err := a.srv.validateEnterpriseRequest(&auth.EnterpriseMeta, true); err != nil {
		return err
	}

	if args.Token != "" { // This shouldn't happen.
		return errors.New("do not provide a token using this endpoint")
	}

	if done, err := a.srv.ForwardRPC("ACL.OIDCAuthURL", args, reply); done {
		return err
	}

	defer metrics.MeasureSince([]string{"acl", "oidc_auth_url"}, time.Now())

	// 1. take args.Data.AuthMethod to get an AuthMethod Validator
	idx, method, err := a.srv.fsm.State().ACLAuthMethodGetByName(nil, auth.AuthMethod, &auth.EnterpriseMeta)
	if err != nil {
		return err
	} else if method == nil {
		return acl.ErrNotFound
	} else if method.Type != "oidc" {
		return acl.ErrNotFound // TODO(sso): bikeshed
	}

	validatorRaw, err := a.srv.loadAuthMethodValidator(idx, method)
	if err != nil {
		return err
	}

	validator := validatorRaw.(*ssoauth.Validator)

	authURL, err := validator.OIDCAuthURL(
		context.Background(),
		auth.RedirectURI,
		auth.ClientNonce,
		auth.Meta,
		&auth.EnterpriseMeta,
	)
	if err != nil {
		return err
	}

	reply.AuthURL = authURL

	return nil
}

// OIDCCallback is the callback endpoint to complete an OIDC login.
func (a *ACL) OIDCCallback(args *structs.ACLOIDCCallbackRequest, reply *structs.ACLToken) error {
	// Strict enforcement for write requests - if not licensed then the request will be denied
	if err := a.srv.licenseManager.FeatureCheck(license.FeatureSSO, false, true); err != nil {
		return err
	}

	if err := a.aclPreCheck(); err != nil {
		return err
	}

	if !a.srv.LocalTokensEnabled() {
		return errAuthMethodsRequireTokenReplication
	}

	if args.Auth == nil {
		return fmt.Errorf("Invalid OIDC Callback request: Missing auth parameters")
	}

	auth := args.Auth
	auth.EnterpriseMeta.Normalize()

	if err := a.srv.validateEnterpriseRequest(&auth.EnterpriseMeta, true); err != nil {
		return err
	}

	if args.Token != "" { // This shouldn't happen.
		return errors.New("do not provide a token using this endpoint")
	}

	if done, err := a.srv.ForwardRPC("ACL.OIDCCallback", args, reply); done {
		return err
	}

	defer metrics.MeasureSince([]string{"acl", "oidc_callback"}, time.Now())

	if auth.State == "" || auth.Code == "" {
		return fmt.Errorf("Invalid OIDC Callback request: Missing state/code parameters")
	}

	// 1. take args.Data.AuthMethod to get an AuthMethod Validator
	idx, method, err := a.srv.fsm.State().ACLAuthMethodGetByName(nil, auth.AuthMethod, &auth.EnterpriseMeta)
	if err != nil {
		return err
	} else if method == nil {
		return acl.ErrNotFound
	} else if method.Type != "oidc" {
		return acl.ErrNotFound // TODO(sso): bikeshed
	}

	validatorRaw, err := a.srv.loadAuthMethodValidator(idx, method)
	if err != nil {
		return err
	}

	validator := validatorRaw.(*ssoauth.Validator)

	ctx := context.Background()
	verifiedIdentity, authMeta, authURLEntMeta, err := validator.OIDCCallback(
		ctx,
		auth.State,
		auth.Code,
		auth.ClientNonce,
	)
	if err != nil {
		return err
	}

	// Double check that we used the same ent meta value for OIDCAuthURL+OIDCCallback RPCs
	// TODO(sso); test this
	if auth.EnterpriseMeta != *authURLEntMeta {
		return acl.ErrPermissionDenied // TODO(sso): bikeshed
	}

	return a.tokenSetFromAuthMethod(
		method,
		&auth.EnterpriseMeta,
		"token created via OIDC login",
		authMeta,
		validator,
		verifiedIdentity,
		&structs.ACLTokenSetRequest{
			Datacenter:   args.Datacenter,
			WriteRequest: args.WriteRequest,
		},
		reply,
	)
}

func (a *ACL) enterpriseAuthMethodTypeValidation(authMethodType string) error {
	if authMethodType != "oidc" {
		return nil
	}

	// For OSS call sites we won't include a comment, but you should assume:
	//
	// - Strict enforcement for write request - if not licensed the request will be denied
	// - Only warn for expiration of a read request
	return a.srv.licenseManager.FeatureCheck(license.FeatureSSO, false, true)
}

func enterpriseAuthMethodValidation(method *structs.ACLAuthMethod, validator authmethod.Validator) error {
	if method.Type == "oidc" && method.MaxTokenTTL == 0 {
		// TODO(sso): test this
		return errors.New("Invalid Auth Method: MaxTokenTTL is required for type=oidc")
	}

	if len(method.NamespaceRules) == 0 {
		return nil
	}

	method.EnterpriseMeta.Normalize()
	if method.EnterpriseMeta.NamespaceOrDefault() != pbnamespace.DefaultName {
		return fmt.Errorf("Invalid Auth Method: NamespaceRules are only allowed in default namespace")
	}

	blankID := validator.NewIdentity()

	for i, rule := range method.NamespaceRules {
		if rule.Selector != "" {
			_, err := bexpr.CreateEvaluatorForType(rule.Selector, nil, blankID.SelectableFields)
			if err != nil {
				return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].Selector: %v", i, err)
			}
		}

		if valid, err := validateNamespaceRuleBindNamespace(rule.BindNamespace, blankID.ProjectedVarNames()); err != nil {
			return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].BindNamespace: %v", i, err)
		} else if !valid {
			return fmt.Errorf("Invalid Auth Method: invalid NamespaceRules[%d].BindNamespace", i)
		}
	}

	return nil
}

func validateNamespaceRuleBindNamespace(bindNamespace string, availableFields []string) (bool, error) {
	if bindNamespace == "" {
		return false, nil
	}

	fakeVarMap := make(map[string]string)
	for _, v := range availableFields {
		fakeVarMap[v] = "fake"
	}

	_, valid, err := computeNamespaceRuleBindNamespace(bindNamespace, fakeVarMap)
	if err != nil {
		return false, err
	}
	return valid, nil
}

func computeTargetEnterpriseMeta(
	method *structs.ACLAuthMethod,
	verifiedIdentity *authmethod.Identity,
) (*acl.EnterpriseMeta, error) {
	var desiredMeta acl.EnterpriseMeta
	if method.NamespaceOrDefault() == acl.DefaultNamespaceName {
		// In Consul >= 1.7.x, the k8s auth method could be configured to map k8s
		// namespaces to Consul namespaces when creating tokens, which would fill
		// verifiedIdentity.EnterpriseMeta.
		//
		// This was deprecated in Consul 1.8.x in favor of NamespaceRules.
		//
		// Both should only work in the default namespace. This check only affects
		// the k8s mapping though - NamespaceRules are bound below (and we validate
		// that they can only be set in the default namespace in the AuthMethodSet
		// handler).
		desiredMeta.Merge(verifiedIdentity.EnterpriseMeta)
	}

	// Fill in the rest off of the method itself.
	desiredMeta.Merge(&method.EnterpriseMeta)

	// Tokens are always bound to share the same partition of their auth method
	// that created them.
	desiredMeta.Partition = method.PartitionOrDefault()

	if len(method.NamespaceRules) == 0 {
		return &desiredMeta, nil
	}

	if !method.EnterpriseMeta.IsSame(&desiredMeta) {
		// If the kube integration overrides, then use that.
		return &desiredMeta, nil
	}

	// Did the auth method higher level config express a desire to change
	// anything?

	// First one that matches wins.
	var matchingRule *structs.ACLAuthMethodNamespaceRule
	for _, rule := range method.NamespaceRules {
		if doesSelectorMatch(rule.Selector, verifiedIdentity.SelectableFields) {
			matchingRule = rule
			break
		}
	}
	if matchingRule == nil {
		return &desiredMeta, nil
	}

	bindNamespace, valid, err := computeNamespaceRuleBindNamespace(matchingRule.BindNamespace, verifiedIdentity.ProjectedVars)
	if err != nil {
		return nil, fmt.Errorf("cannot compute bind namespace from rule %q: %v", matchingRule.BindNamespace, err)
	} else if !valid {
		return nil, fmt.Errorf("computed bind namespace from rule %q is invalid: %q", matchingRule.BindNamespace, bindNamespace)
	}

	if bindNamespace == "" {
		return &desiredMeta, nil
	}

	return &acl.EnterpriseMeta{
		Partition: method.PartitionOrDefault(),
		Namespace: bindNamespace,
	}, nil
}

// computeNamespaceRuleBindNamespace processes the HIL for the provided bind
// namespace using the verified fields.
//
// - If the HIL is invalid ("", false, AN_ERROR) is returned.
// - If the computed name is not valid ("INVALID_NAME", false, nil) is returned.
// - If the computed name is valid ("VALID_NAME", true, nil) is returned.
func computeNamespaceRuleBindNamespace(bindNamespace string, projectedVars map[string]string) (string, bool, error) {
	bindNamespace, err := template.InterpolateHIL(bindNamespace, projectedVars, true)
	if err != nil {
		return "", false, err
	}

	valid := dns.IsValidLabel(bindNamespace)

	return bindNamespace, valid, nil
}

func getTokenNamespaceDefaults(ws memdb.WatchSet, s *state.Store, entMeta *acl.EnterpriseMeta) ([]string, []string, error) {
	_, ns, err := s.NamespaceRead(ws, state.Query{
		Value:          entMeta.NamespaceOrDefault(),
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(entMeta.PartitionOrDefault()),
	})
	if err != nil {
		return nil, nil, err
	}
	if ns == nil || ns.ACLs == nil {
		return nil, nil, nil
	}

	var policyIDs []string
	for _, policy := range ns.ACLs.PolicyDefaults {
		policyIDs = append(policyIDs, policy.ID)
	}

	var roleIDs []string
	for _, role := range ns.ACLs.RoleDefaults {
		roleIDs = append(roleIDs, role.ID)
	}

	return policyIDs, roleIDs, nil
}
