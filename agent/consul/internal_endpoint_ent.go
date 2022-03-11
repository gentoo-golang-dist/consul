//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	memdb "github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/consul/authmethod/ssoauth"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

// Exporting partitions returns the list of partition names that define the given partition as
// a consumer via exported-services.
func (m *Internal) ExportingPartitions(args *structs.ServiceSpecificRequest, reply *structs.IndexedPartitionNames) error {
	if done, err := m.srv.ForwardRPC("Internal.ExportingPartitions", args, reply); done {
		return err
	}
	if err := m.srv.ensurePartitionsLicensed(); err != nil {
		return err
	}
	if args.ServiceName == "" {
		return fmt.Errorf("Must provide a service name")
	}
	if args.EnterpriseMeta.Partition == "" {
		return fmt.Errorf("Must provide a partition name")
	}

	var authzContext acl.AuthorizerContext
	authz, err := m.srv.ResolveTokenAndDefaultMeta(args.Token, &args.EnterpriseMeta, &authzContext)
	if err != nil {
		return err
	}
	if err := authz.ToAllowAuthorizer().ServiceWriteAllowed(args.ServiceName, &authzContext); err != nil {
		return err
	}

	return m.srv.blockingQuery(
		&args.QueryOptions,
		&reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, partitions, err := state.ExportingPartitions(ws, args.Partition)
			if err != nil {
				return err
			}

			reply.Index = index
			reply.Partitions = partitions
			return nil
		})
}

// OIDCAuthMethods is an unauthenticated request to list available auth methods.
func (m *Internal) OIDCAuthMethods(args *structs.DCSpecificRequest,
	reply *structs.InternalOIDCAuthMethodListResponse) error {
	if err := m.aclPreCheck(); err != nil {
		return err
	}

	// Only warn for expiration of a read request
	_ = m.srv.licenseManager.FeatureCheck(license.FeatureSSO, false, true)

	if done, err := m.srv.ForwardRPC("Internal.OIDCAuthMethods", args, reply); done {
		return err
	}

	if err := m.srv.validateEnterpriseRequest(&args.EnterpriseMeta, false); err != nil {
		return err
	}

	return m.srv.blockingQuery(&args.QueryOptions, &reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, methods, err := state.ACLAuthMethodList(ws, args.WithWildcardNamespace())
			if err != nil {
				return err
			}

			var result structs.InternalOIDCAuthMethods
			for _, method := range methods {
				if method.Type == "oidc" {
					result = append(result, &structs.InternalOIDCAuthMethod{
						Name:           method.Name,
						DisplayName:    method.DisplayName,
						Kind:           inferOIDCKind(method),
						EnterpriseMeta: method.EnterpriseMeta,
					})
				}
			}
			result.Sort()

			reply.Index, reply.AuthMethods = index, result
			return nil
		})
}

// https://connect2id.com/products/nimbus-oauth-openid-connect-sdk/openid-connect-providers
var oidcKindByHostSuffixes = map[string]string{
	".google.com":          "google", // https://accounts.google.com/.well-known/openid-configuration
	".okta.com":            "okta",
	".auth0.com":           "auth0",
	".microsoftonline.com": "microsoft", // https://login.microsoftonline.com/fabrikamb2c.onmicrosoft.com/v2.0/.well-known/openid-configuration
}

func inferOIDCKind(method *structs.ACLAuthMethod) string {
	if method.Type != "oidc" {
		return ""
	}

	var config ssoauth.Config
	if err := authmethod.ParseConfig(method.Config, &config); err != nil {
		return ""
	}
	oidcDiscoveryURL := config.OIDCDiscoveryURL
	if oidcDiscoveryURL == "" {
		return ""
	}

	u, err := url.Parse(oidcDiscoveryURL)
	if err != nil {
		return ""
	}

	var host string
	if strings.Contains(u.Host, ":") {
		// This can be either of the form [host] or [host]:[port]
		host, _, err = net.SplitHostPort(u.Host)
		if err != nil {
			return ""
		}
	} else {
		host = u.Host
	}

	for suffix, logo := range oidcKindByHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return logo
		}
	}
	return ""
}

func (m *Internal) aclPreCheck() error {
	if !m.srv.config.ACLsEnabled {
		return acl.ErrDisabled
	}
	return nil
}
