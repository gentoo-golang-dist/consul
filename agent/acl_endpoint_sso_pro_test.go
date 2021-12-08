//go:build consulent && consulpro
// +build consulent,consulpro

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
)

func TestACLEndpoint_Enterprise_OIDC(t *testing.T) {
	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	method := &structs.ACLAuthMethod{
		Name: "test-method-oidc",
		Type: "oidc",
		Config: map[string]interface{}{
			"JWTSupportedAlgs":    []string{"ES256"},
			"OIDCDiscoveryURL":    "https://localhost:8443/",
			"OIDCClientID":        "abc",
			"OIDCClientSecret":    "def",
			"AllowedRedirectURIs": []string{"https://example.com"},
			"ClaimMappings": map[string]string{
				"first_name":   "name",
				"/org/primary": "primary_org",
			},
			"ListClaimMappings": map[string]string{
				"https://consul.test/groups": "groups",
			},
			"BoundAudiences": []string{"abc"},
		},
	}

	t.Run("AuthMethodCreate", func(t *testing.T) {
		// this is the important CRUD one to check
		req, err := http.NewRequest("PUT", "/v1/acl/auth-method?token="+TestDefaultInitialManagementToken, jsonBody(method))
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLAuthMethodCreate(resp, req)
		require.Nil(t, obj)
		testutil.RequireErrorContains(t, err, `Feature "SSO" is unlicensed`)
	})

	// Luckily to test the next ones we don't actually need to already have
	// data in the state machine, which is good because we can't insert it in
	// consulpro.

	t.Run("OIDCAuthURL", func(t *testing.T) {
		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:  "fake-oidc",
			RedirectURI: "https://example.com",
			ClientNonce: "my-nonce",
			Meta:        map[string]string{"foo": "bar"},
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.Nil(t, obj)
		testutil.RequireErrorContains(t, err, `Feature "SSO" is unlicensed`)
	})

	t.Run("OIDCCallback", func(t *testing.T) {
		params := &structs.ACLOIDCCallbackParams{
			AuthMethod:  "fake-oidc",
			State:       "fake-state",
			Code:        "fake-code",
			ClientNonce: "my-nonce",
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/callback", jsonBody(params))
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCCallback(resp, req)
		require.Nil(t, obj)
		testutil.RequireErrorContains(t, err, `Feature "SSO" is unlicensed`)
	})
}
