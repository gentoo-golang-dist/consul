//go:build consulent

package ssoauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth"
)

func init() {
	authmethod.Register("oidc", func(logger hclog.Logger, method *structs.ACLAuthMethod) (authmethod.Validator, error) {
		v, err := NewValidator(logger, method)
		if err != nil {
			return nil, err
		}
		return v, nil
	})
}

func validateType(typ string) error {
	switch typ {
	case "oidc", "jwt":
	default:
		return fmt.Errorf("type should be either %q or %q", "oidc", "jwt")
	}
	return nil
}

type statePayload struct {
	clientNonce string
	meta        map[string]string
	entMeta     *acl.EnterpriseMeta
}

// authURL returns a URL used for redirection to receive an
// authorization code.  This path requires a role name, or that a
// default_role has been configured.  Because this endpoint is
// unauthenticated, the response to invalid or non-OIDC roles is
// intentionally non-descriptive and will simply be an empty string.
func (v *Validator) OIDCAuthURL(
	ctx context.Context,
	redirectURI string,
	clientNonce string,
	meta map[string]string,
	entMeta *acl.EnterpriseMeta,
) (string, error) {
	return v.oa.GetAuthCodeURL(ctx, redirectURI, statePayload{
		clientNonce: clientNonce,
		meta:        meta,
		entMeta:     entMeta,
	})
}

func (v *Validator) OIDCCallback(ctx context.Context, state, code, clientNonce string) (
	*authmethod.Identity,
	map[string]string,
	*acl.EnterpriseMeta,
	error,
) {
	c, rawPayload, err := v.oa.ClaimsFromAuthCode(ctx, state, code)
	if err != nil {
		return nil, nil, nil, err
	}

	payload, ok := rawPayload.(statePayload)
	if !ok {
		return nil, nil, nil, fmt.Errorf("oidc callback payload is of an unexpected type %T", rawPayload)
	}

	// If a client_nonce was provided at the start of the auth process as part
	// of the auth_url request, require that it is present and matching during
	// the callback phase.
	if payload.clientNonce != "" && subtle.ConstantTimeCompare([]byte(clientNonce), []byte(payload.clientNonce)) != 1 {
		return nil, nil, nil, errors.New("invalid client_nonce")
	}

	return v.identityFromClaims(c), payload.meta, payload.entMeta, nil
}

func (v *Validator) ssoEntMetaFromClaims(_ *oidcauth.Claims) *acl.EnterpriseMeta {
	return nil
}

// enterpriseConfig is the set of fields exclusive to OIDC. These are
// technically public knowledge, but by keeping them out of the main Config
// struct the mapstructure decoder will give us errors for free if someone
// tries to configure an oidc-specific setting in CE.
type enterpriseConfig struct {
	OIDCClientID        string   `json:",omitempty"`
	OIDCClientSecret    string   `json:",omitempty"`
	OIDCScopes          []string `json:",omitempty"`
	OIDCACRValues       []string `json:",omitempty"`
	AllowedRedirectURIs []string `json:",omitempty"`
	VerboseOIDCLogging  bool     `json:",omitempty"`
}

func (c *Config) enterpriseConvertForLibrary(ssoConfig *oidcauth.Config) {
	// just for type=oidc
	ssoConfig.OIDCClientID = c.OIDCClientID
	ssoConfig.OIDCClientSecret = c.OIDCClientSecret
	ssoConfig.OIDCScopes = c.OIDCScopes
	ssoConfig.OIDCACRValues = c.OIDCACRValues
	ssoConfig.AllowedRedirectURIs = c.AllowedRedirectURIs
	ssoConfig.VerboseOIDCLogging = c.VerboseOIDCLogging
}
