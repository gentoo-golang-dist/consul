//go:build consulent && !consulpro
// +build consulent,!consulpro

package agent

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2/jwt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
)

// These tests do not run with consulpro tag because the builtin license for
// that build does not include SSO.

func TestACLEndpoint_Enterprise_OIDC_Functions_Fail_jwt(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	pubKey, _ := oidcServer.SigningKeys()

	type mConfig = map[string]interface{}
	cases := map[string]struct {
		f         func(config mConfig)
		issuer    string
		expectErr string
	}{
		"success - jwt static keys": {func(config mConfig) {
			config["BoundIssuer"] = "https://legit.issuer.internal/"
			config["JWTValidationPubKeys"] = []string{pubKey}
		},
			"https://legit.issuer.internal/",
			""},
		"success - jwt jwks": {func(config mConfig) {
			config["JWKSURL"] = oidcServer.Addr() + "/certs"
			config["JWKSCACert"] = oidcServer.CACert()
		},
			"https://legit.issuer.internal/",
			""},
		"success - jwt oidc discovery": {func(config mConfig) {
			config["OIDCDiscoveryURL"] = oidcServer.Addr()
			config["OIDCDiscoveryCACert"] = oidcServer.CACert()
		},
			oidcServer.Addr(),
			""},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			method, err := upsertTestCustomizedAuthMethod(a.RPC, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
				method.Type = "jwt"
				method.Config = map[string]interface{}{
					"JWTSupportedAlgs": []string{"ES256"},
					"ClaimMappings": map[string]string{
						"first_name":   "name",
						"/org/primary": "primary_org",
					},
					"ListClaimMappings": map[string]string{
						"https://consul.test/groups": "groups",
					},
					"BoundAudiences": []string{"https://consul.test"},
				}
				if tc.f != nil {
					tc.f(method.Config)
				}
			})
			require.NoError(t, err)

			t.Run("OIDCAuthURL should fail", func(t *testing.T) {
				params := &structs.ACLOIDCAuthURLParams{
					AuthMethod:  method.Name,
					RedirectURI: "https://example.com",
					ClientNonce: "my-nonce",
					Meta:        map[string]string{"foo": "bar"},
				}
				req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
				resp := httptest.NewRecorder()
				_, err := a.srv.ACLOIDCAuthURL(resp, req)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, acl.ErrNotFound, err)
			})

			t.Run("OIDCCallback should fail", func(t *testing.T) {
				params := &structs.ACLOIDCAuthURLParams{
					AuthMethod:  method.Name,
					RedirectURI: "https://example.com",
					ClientNonce: "my-nonce",
					Meta:        map[string]string{"foo": "bar"},
				}
				req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
				resp := httptest.NewRecorder()
				_, err := a.srv.ACLOIDCAuthURL(resp, req)

				// Since the auth method type makes no sense we early fail before
				// touching go-sso
				require.Equal(t, acl.ErrNotFound, err)
			})
		})
	}
}

func TestACLEndpoint_Enterprise_LoginLogout_oidc_fails(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	// spin up a fake oidc server
	method, oidcServer := setupOIDC(t, a.RPC)

	cl := jwt.Claims{
		Subject: "r3qXcK2bix9eFECzsU3Sbmh0K16fatW6@clients",
		// 	Audience:  jwt.Audience{"https://consul.test"},
		Issuer:    oidcServer.Addr(),
		NotBefore: jwt.NewNumericDate(time.Now().Add(-5 * time.Second)),
		Expiry:    jwt.NewNumericDate(time.Now().Add(5 * time.Second)),
	}

	type orgs struct {
		Primary string `json:"primary"`
	}

	privateCl := struct {
		FirstName string   `json:"first_name"`
		Org       orgs     `json:"org"`
		Groups    []string `json:"https://consul.test/groups"`
	}{
		FirstName: "jeff2",
		Org:       orgs{"engineering"},
		Groups:    []string{"foo", "bar"},
	}

	jwtData, err := oidcauthtest.SignJWT("", cl, privateCl)
	require.NoError(t, err)

	loginInput := &structs.ACLLoginParams{
		AuthMethod:  method.Name,
		BearerToken: jwtData,
	}

	req, _ := http.NewRequest("POST", "/v1/acl/login", jsonBody(loginInput))
	req.Header.Add("X-Consul-Namespace", "foo")
	resp := httptest.NewRecorder()
	_, err = a.srv.ACLLogin(resp, req)
	testutil.RequireErrorContains(t, err, `ClaimsFromJWT is incompatible with type "oidc"`)
}

func TestACLEndpoint_Enterprise_OIDCAuthURL(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	t.Run("normal case", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, a.RPC)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		require.True(t, strings.HasPrefix(authURL, oidcServer.Addr()+"/auth?"))

		au, err := url.Parse(authURL)
		require.NoError(t, err)

		expected := map[string]string{
			"client_id":     "abc",
			"redirect_uri":  "https://example.com",
			"response_type": "code",
			"scope":         "openid",
		}
		for k, v := range expected {
			assert.Equal(t, v, au.Query().Get(k), "key %q is incorrect", k)
		}

		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("nonce"))
		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("state"))
	})

	t.Run("invalid redirect uri", func(t *testing.T) {
		method, _ := setupOIDC(t, a.RPC)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "http://bitc0in-4-less.cx",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		_, err := a.srv.ACLOIDCAuthURL(resp, req)
		testutil.RequireErrorContains(t, err, "unauthorized redirect_uri: http://bitc0in-4-less.cx")
	})

	t.Run("missing redirect uri", func(t *testing.T) {
		method, _ := setupOIDC(t, a.RPC)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		_, err := a.srv.ACLOIDCAuthURL(resp, req)
		testutil.RequireErrorContains(t, err, "missing redirect_uri")
	})
}

func TestACLEndpoint_Enterprise_OIDCCallback(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	_, err := upsertTestNamespace(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", nil)
	require.NoError(t, err)

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	sampleClaims := func(nonce string) map[string]interface{} {
		return map[string]interface{}{
			"nonce":      nonce,
			"first_name": "jeff2",
			"org": map[string]interface{}{
				"primary": "engineering",
			},
			"https://consul.test/groups": []interface{}{"foo", "bar"},
		}
	}

	t.Run("successful login no partition", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, a.RPC)

		_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.Namespace = "foo"
			rule.AuthMethod = method.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "test--${value.name}--${value.primary_org}"
			rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
		})
		require.NoError(t, err)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		params2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:     method.Name,
			State:          state,
			Code:           "abc",
			ClientNonce:    "my-nonce",
			EnterpriseMeta: fooMeta,
		}

		req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback", jsonBody(params2))
		req2.Header.Add("X-Consul-Namespace", "foo")
		resp2 := httptest.NewRecorder()
		obj2, err := a.srv.ACLOIDCCallback(resp2, req2)
		require.NoError(t, err)

		token, ok := obj2.(*structs.ACLToken)
		require.True(t, ok)

		require.Equal(t, method.Name, token.AuthMethod)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, token.Description)
		require.True(t, token.Local)
		require.Len(t, token.Roles, 0)
		require.Len(t, token.ServiceIdentities, 1)
		svcid := token.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

	t.Run("successful login empty partition", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, a.RPC)

		_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.Namespace = "foo"
			rule.AuthMethod = method.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "test--${value.name}--${value.primary_org}"
			rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
		})
		require.NoError(t, err)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		params2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:     method.Name,
			State:          state,
			Code:           "abc",
			ClientNonce:    "my-nonce",
			EnterpriseMeta: fooMeta,
		}

		req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback?partition=", jsonBody(params2))
		req2.Header.Add("X-Consul-Namespace", "foo")
		resp2 := httptest.NewRecorder()
		obj2, err := a.srv.ACLOIDCCallback(resp2, req2)
		require.NoError(t, err)

		token, ok := obj2.(*structs.ACLToken)
		require.True(t, ok)

		require.Equal(t, method.Name, token.AuthMethod)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, token.Description)
		require.True(t, token.Local)
		require.Len(t, token.Roles, 0)
		require.Len(t, token.ServiceIdentities, 1)
		svcid := token.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

	t.Run("successful login default partition", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, a.RPC)

		_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.Namespace = "foo"
			rule.AuthMethod = method.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "test--${value.name}--${value.primary_org}"
			rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
		})
		require.NoError(t, err)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		params2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:     method.Name,
			State:          state,
			Code:           "abc",
			ClientNonce:    "my-nonce",
			EnterpriseMeta: fooMeta,
		}

		req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback?partition=default", jsonBody(params2))
		req2.Header.Add("X-Consul-Namespace", "foo")
		resp2 := httptest.NewRecorder()
		obj2, err := a.srv.ACLOIDCCallback(resp2, req2)
		require.NoError(t, err)

		token, ok := obj2.(*structs.ACLToken)
		require.True(t, ok)

		require.Equal(t, method.Name, token.AuthMethod)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, token.Description)
		require.True(t, token.Local)
		require.Len(t, token.Roles, 0)
		require.Len(t, token.ServiceIdentities, 1)
		svcid := token.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

	t.Run("nearly successful login - no binding rules", func(t *testing.T) {
		method, oidcServer := setupOIDC(t, a.RPC)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		params2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:     method.Name,
			State:          state,
			Code:           "abc",
			ClientNonce:    "my-nonce",
			EnterpriseMeta: fooMeta,
		}

		req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback", jsonBody(params2))
		req2.Header.Add("X-Consul-Namespace", "foo")
		resp2 := httptest.NewRecorder()
		_, err = a.srv.ACLOIDCCallback(resp2, req2)
		testutil.RequireErrorContains(t, err, "Permission denied")
	})
}

func TestACLEndpoint_Enterprise_OIDCAuthURLInPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")
	const partition = "foo-team"
	_, err := upsertTestPartition(a.rpcClientPartitions, TestDefaultInitialManagementToken, partition, nil)
	require.NoError(t, err)
	_, err = upsertTestNamespaceInPartition(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", partition, nil)
	require.NoError(t, err)

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo"}

	t.Run("normal case", func(t *testing.T) {

		method, oidcServer := setupOIDCInPartition(t, a.RPC, partition)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}
		//check it's not in default partition
		{
			req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
			resp := httptest.NewRecorder()
			_, err := a.srv.ACLOIDCAuthURL(resp, req)
			require.Errorf(t, err, "ACL not found")
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url?partition="+partition, jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		require.True(t, strings.HasPrefix(authURL, oidcServer.Addr()+"/auth?"))

		au, err := url.Parse(authURL)
		require.NoError(t, err)

		expected := map[string]string{
			"client_id":     "abc",
			"redirect_uri":  "https://example.com",
			"response_type": "code",
			"scope":         "openid",
		}
		for k, v := range expected {
			assert.Equal(t, v, au.Query().Get(k), "key %q is incorrect", k)
		}

		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("nonce"))
		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("state"))
	})

	t.Run("invalid redirect uri", func(t *testing.T) {
		method, _ := setupOIDCInPartition(t, a.RPC, partition)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "http://bitc0in-4-less.cx",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url?partition="+partition, jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		_, err := a.srv.ACLOIDCAuthURL(resp, req)
		testutil.RequireErrorContains(t, err, "unauthorized redirect_uri: http://bitc0in-4-less.cx")
	})

	t.Run("missing redirect uri", func(t *testing.T) {
		method, _ := setupOIDCInPartition(t, a.RPC, partition)

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url?partition="+partition, jsonBody(params))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		_, err := a.srv.ACLOIDCAuthURL(resp, req)
		testutil.RequireErrorContains(t, err, "missing redirect_uri")
	})
}

func TestACLEndpoint_Enterprise_OIDCCallbackInPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	a := NewTestAgent(t, TestACLConfigWithParams(nil))
	defer a.Shutdown()

	testrpc.WaitForLeader(t, a.RPC, "dc1")

	const partition = "foo-team"
	_, err := upsertTestPartition(a.rpcClientPartitions, TestDefaultInitialManagementToken, partition, nil)
	require.NoError(t, err)
	_, err = upsertTestNamespaceInPartition(a.RPC, TestDefaultInitialManagementToken, "dc1", "foo", partition, nil)
	require.NoError(t, err)

	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	fooMeta := structs.EnterpriseMeta{Namespace: "foo", Partition: partition}

	sampleClaims := func(nonce string) map[string]interface{} {
		return map[string]interface{}{
			"nonce":      nonce,
			"first_name": "jeff2",
			"org": map[string]interface{}{
				"primary": "engineering",
			},
			"https://consul.test/groups": []interface{}{"foo", "bar"},
		}
	}

	t.Run("successful login in partition", func(t *testing.T) {
		method, oidcServer := setupOIDCInPartition(t, a.RPC, partition)

		_, err = upsertTestCustomizedBindingRule(a.RPC, TestDefaultInitialManagementToken, "dc1", func(rule *structs.ACLBindingRule) {
			rule.Namespace = "foo"
			rule.Partition = partition
			rule.AuthMethod = method.Name
			rule.BindType = structs.BindingRuleBindTypeService
			rule.BindName = "test--${value.name}--${value.primary_org}"
			rule.Selector = "value.name == jeff2 and value.primary_org == engineering and foo in list.groups"
		})
		require.NoError(t, err)

		paramsFoo := &structs.ACLOIDCAuthURLParams{
			AuthMethod:     method.Name,
			RedirectURI:    "https://example.com",
			ClientNonce:    "my-nonce",
			Meta:           map[string]string{"foo": "bar"},
			EnterpriseMeta: fooMeta,
		}

		params := &structs.ACLOIDCAuthURLParams{
			AuthMethod:  method.Name,
			RedirectURI: "https://example.com",
			ClientNonce: "my-nonce",
			Meta:        map[string]string{"foo": "bar"},
		}

		{
			req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(params))
			req.Header.Add("X-Consul-Namespace", "foo")
			resp := httptest.NewRecorder()
			_, err := a.srv.ACLOIDCAuthURL(resp, req)
			require.Errorf(t, err, "ACL not found")
		}
		req, _ := http.NewRequest("POST", "/v1/acl/oidc/auth-url", jsonBody(paramsFoo))
		req.Header.Add("X-Consul-Namespace", "foo")
		resp := httptest.NewRecorder()
		obj, err := a.srv.ACLOIDCAuthURL(resp, req)
		require.NoError(t, err)

		authURLResponse, ok := obj.(*structs.ACLOIDCAuthURLResponse)
		require.True(t, ok)

		authURL := authURLResponse.AuthURL

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		paramsFoo2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:     method.Name,
			State:          state,
			Code:           "abc",
			ClientNonce:    "my-nonce",
			EnterpriseMeta: fooMeta,
		}
		params2 := &structs.ACLOIDCCallbackParams{
			AuthMethod:  method.Name,
			State:       state,
			Code:        "abc",
			ClientNonce: "my-nonce",
		}

		{
			req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback", jsonBody(params2))
			resp2 := httptest.NewRecorder()
			_, err := a.srv.ACLOIDCCallback(resp2, req2)
			require.Errorf(t, err, "ACL not found")
		}
		req2, _ := http.NewRequest("POST", "/v1/acl/oidc/callback", jsonBody(paramsFoo2))
		req2.Header.Add("X-Consul-Namespace", "foo")
		resp2 := httptest.NewRecorder()
		obj2, err := a.srv.ACLOIDCCallback(resp2, req2)
		require.NoError(t, err)

		token, ok := obj2.(*structs.ACLToken)
		require.True(t, ok)

		require.Equal(t, method.Name, token.AuthMethod)
		require.Equal(t, method.Partition, token.Partition)
		require.Equal(t, `token created via OIDC login: {"foo":"bar"}`, token.Description)
		require.True(t, token.Local)
		require.Len(t, token.Roles, 0)
		require.Len(t, token.ServiceIdentities, 1)
		svcid := token.ServiceIdentities[0]
		require.Len(t, svcid.Datacenters, 0)
		require.Equal(t, "test--jeff2--engineering", svcid.ServiceName)
	})

}

func setupOIDCInPartition(t *testing.T, rpc rpcFn, partition string) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	// spin up a fake oidc server
	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	method, err := upsertTestCustomizedAuthMethod(rpc, TestDefaultInitialManagementToken, "dc1", func(method *structs.ACLAuthMethod) {
		method.Namespace = "foo"
		method.Partition = partition
		method.Type = "oidc"
		method.MaxTokenTTL = 5 * time.Minute
		method.Config = map[string]interface{}{
			"JWTSupportedAlgs":    []string{"ES256"},
			"OIDCDiscoveryURL":    oidcServer.Addr(),
			"OIDCDiscoveryCACert": oidcServer.CACert(),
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
		}
	})
	require.NoError(t, err)

	return method, oidcServer
}

func setupOIDC(t *testing.T, rpc rpcFn) (*structs.ACLAuthMethod, *oidcauthtest.Server) {
	return setupOIDCInPartition(t, rpc, "")
}

func getQueryParam(t *testing.T, inputURL, param string) string {
	t.Helper()

	m, err := url.ParseQuery(inputURL)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := m[param]
	if !ok {
		t.Fatalf("query param %q not found", param)
	}
	return v[0]
}
