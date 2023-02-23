//go:build consulent
// +build consulent

package ssoauth

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2/jwt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/sdk/testutil"
)

// NOTES:
//
// In general the tests in this file are meant to exercise consul enterprise
// specific functionality only (OIDC). These are not meant as a full
// replacement for the other acl tests in sso_test.go

func TestOIDC_NewValidator_Enterprise(t *testing.T) {
	nullLogger := hclog.NewNullLogger()
	type AM = *structs.ACLAuthMethod

	makeAuthMethod := func(typ string, f func(method AM)) *structs.ACLAuthMethod {
		method := &structs.ACLAuthMethod{
			Name:        "test-" + typ,
			Description: typ + " test",
			Type:        typ,
			Config:      map[string]interface{}{},
		}
		if f != nil {
			f(method)
		}
		return method
	}

	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	// Note that we won't test ALL of the available config variations here.
	// The go-sso library has exhaustive tests.
	for name, tc := range map[string]struct {
		method    *structs.ACLAuthMethod
		expectErr string
	}{
		"normal oidc": {makeAuthMethod("oidc", func(method AM) {
			method.Config["OIDCDiscoveryURL"] = oidcServer.Addr()
			method.Config["OIDCDiscoveryCACert"] = oidcServer.CACert()
			method.Config["OIDCClientID"] = "abc"
			method.Config["OIDCClientSecret"] = "def"
			method.Config["AllowedRedirectURIs"] = []string{"https://example.com"}
		}), ""},
	} {
		tc := tc
		t.Run(name, func(t *testing.T) {
			v, err := NewValidator(nullLogger, tc.method)
			if tc.expectErr != "" {
				testutil.RequireErrorContains(t, err, tc.expectErr)
				require.Nil(t, v)
			} else {
				require.NoError(t, err)
				require.NotNil(t, v)
				v.Stop()
			}
		})
	}
}

func setupOIDC(t *testing.T) (*Validator, *oidcauthtest.Server) {
	t.Helper()

	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")

	config := map[string]interface{}{
		"JWTSupportedAlgs":    []string{"ES256"},
		"OIDCDiscoveryURL":    oidcServer.Addr(),
		"OIDCDiscoveryCACert": oidcServer.CACert(),
		"OIDCClientID":        "abc",
		"OIDCClientSecret":    "def",
		"OIDCACRValues":       []string{"acr1", "acr2"},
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

	method := &structs.ACLAuthMethod{
		Name:   "test-method",
		Type:   "oidc",
		Config: config,
	}

	nullLogger := hclog.NewNullLogger()
	v, err := NewValidator(nullLogger, method)
	require.NoError(t, err)
	return v, oidcServer
}

func TestOIDC_OIDCAuthURL_Enterprise(t *testing.T) {
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

	t.Run("normal case", func(t *testing.T) {
		v, oidcServer := setupOIDC(t)

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			map[string]string{"foo": "bar"},
			&fooMeta,
		)
		require.NoError(t, err)

		require.True(t, strings.HasPrefix(authURL, oidcServer.Addr()+"/auth?"))

		au, err := url.Parse(authURL)
		require.NoError(t, err)

		expected := map[string]string{
			"client_id":     "abc",
			"redirect_uri":  "https://example.com",
			"response_type": "code",
			"scope":         "openid",
			// optional values
			"acr_values": "acr1 acr2",
		}
		for k, v := range expected {
			assert.Equal(t, v, au.Query().Get(k), "key %q is incorrect", k)
		}

		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("nonce"))
		assert.Regexp(t, `^[a-z0-9]{40}$`, au.Query().Get("state"))
	})

	t.Run("invalid redirect uri", func(t *testing.T) {
		v, _ := setupOIDC(t)

		_, err := v.OIDCAuthURL(
			context.Background(),
			"http://bitc0in-4-less.cx",
			"my-nonce",
			map[string]string{"foo": "bar"},
			&fooMeta,
		)
		testutil.RequireErrorContains(t, err, "unauthorized redirect_uri: http://bitc0in-4-less.cx")
	})

	t.Run("missing redirect uri", func(t *testing.T) {
		v, _ := setupOIDC(t)

		_, err := v.OIDCAuthURL(
			context.Background(),
			"",
			"my-nonce",
			map[string]string{"foo": "bar"},
			&fooMeta,
		)
		testutil.RequireErrorContains(t, err, "missing redirect_uri")
	})
}

func TestOIDC_OIDCCallback_Enterprise(t *testing.T) {
	fooMeta := acl.EnterpriseMeta{Namespace: "foo"}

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

	t.Run("successful login", func(t *testing.T) {
		v, oidcServer := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		id, payload, entMeta, err := v.OIDCCallback(
			context.Background(),
			state, "abc", "my-nonce",
		)
		require.NoError(t, err)

		require.Equal(t, origPayload, payload)
		require.Equal(t, fooMeta, *entMeta)

		authmethod.RequireIdentityMatch(t, id, map[string]string{
			"value.name":        "jeff2",
			"value.primary_org": "engineering",
		},
			"value.name == jeff2",
			"value.name != jeff",
			"value.primary_org == engineering",
			"foo in list.groups",
			"bar in list.groups",
			"salt not in list.groups",
		)
	})

	t.Run("failed login - bad nonce", func(t *testing.T) {
		v, oidcServer := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		state := getQueryParam(t, authURL, "state")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims("bad nonce"))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			state, "abc", "my-nonce",
		)
		testutil.RequireErrorContains(t, err, "Invalid ID token nonce")
	})

	t.Run("missing state", func(t *testing.T) {
		v, _ := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		_, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			"", "abc", "my-nonce",
		)
		testutil.RequireErrorContains(t, err, "Expired or missing OAuth state")
	})

	t.Run("unknown state", func(t *testing.T) {
		v, _ := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		_, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			"not_a_state", "abc", "my-nonce",
		)
		testutil.RequireErrorContains(t, err, "Expired or missing OAuth state")
	})

	t.Run("valid state, missing code", func(t *testing.T) {
		v, _ := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		state := getQueryParam(t, authURL, "state")

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			state, "", "my-nonce",
		)
		testutil.RequireErrorContains(t, err, "OAuth code parameter not provided")
	})

	t.Run("failed code exchange", func(t *testing.T) {
		v, oidcServer := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		state := getQueryParam(t, authURL, "state")

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			state, "wrong_code", "my-nonce",
		)
		testutil.RequireErrorContains(t, err, "cannot fetch token")
	})

	t.Run("invalid client nonce", func(t *testing.T) {
		v, oidcServer := setupOIDC(t)

		origPayload := map[string]string{"foo": "bar"}

		authURL, err := v.OIDCAuthURL(
			context.Background(),
			"https://example.com",
			"my-nonce",
			origPayload,
			&fooMeta,
		)
		require.NoError(t, err)

		state := getQueryParam(t, authURL, "state")
		nonce := getQueryParam(t, authURL, "nonce")

		// set provider claims that will be returned by the mock server
		oidcServer.SetCustomClaims(sampleClaims(nonce))

		// set mock provider's expected code
		oidcServer.SetExpectedAuthCode("abc")

		_, _, _, err = v.OIDCCallback(
			context.Background(),
			state, "abc", "wrong-nonce",
		)
		testutil.RequireErrorContains(t, err, "invalid client_nonce")
	})
}

func TestOIDC_ValidateLogin_Fails_Enterprise(t *testing.T) {
	type mConfig = map[string]interface{}

	oidcServer := oidcauthtest.Start(t)
	oidcServer.SetClientCreds("abc", "def")
	_, privKey := oidcServer.SigningKeys()

	method := &structs.ACLAuthMethod{
		Name: "test-method",
		Type: "oidc",
		Config: map[string]interface{}{
			"JWTSupportedAlgs": []string{"ES256"},
			"ClaimMappings": map[string]string{
				"first_name":   "name",
				"/org/primary": "primary_org",
			},
			"ListClaimMappings": map[string]string{
				"https://consul.test/groups": "groups",
			},
			"BoundAudiences":      []string{"abc"},
			"OIDCDiscoveryURL":    oidcServer.Addr(),
			"OIDCDiscoveryCACert": oidcServer.CACert(),
			"OIDCClientID":        "abc",
			"OIDCClientSecret":    "def",
			"AllowedRedirectURIs": []string{"https://example.com"},
			"OIDCACRValues":       []string{"acr1", "acr2"},
		},
	}

	nullLogger := hclog.NewNullLogger()
	v, err := NewValidator(nullLogger, method)
	require.NoError(t, err)

	cl := jwt.Claims{
		Subject:   "r3qXcK2bix9eFECzsU3Sbmh0K16fatW6@clients",
		Audience:  jwt.Audience{"https://consul.test"},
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

	jwtData, err := oidcauthtest.SignJWT(privKey, cl, privateCl)
	require.NoError(t, err)

	_, err = v.ValidateLogin(context.Background(), jwtData)
	testutil.RequireErrorContains(t, err, `ClaimsFromJWT is incompatible with type "oidc"`)
}

func TestJWT_OIDC_Functions_Fail_Enterprise(t *testing.T) {
	type mConfig = map[string]interface{}

	setup := func(t *testing.T, typ string, f func(config mConfig)) *Validator {
		t.Helper()

		config := map[string]interface{}{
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
		if f != nil {
			f(config)
		}

		method := &structs.ACLAuthMethod{
			Name:   "test-method",
			Type:   typ,
			Config: config,
		}

		nullLogger := hclog.NewNullLogger()
		v, err := NewValidator(nullLogger, method)
		require.NoError(t, err)
		return v
	}

	oidcServer := oidcauthtest.Start(t)
	pubKey, _ := oidcServer.SigningKeys()

	cases := map[string]struct {
		typ       string
		f         func(config mConfig)
		issuer    string
		expectErr string
	}{
		"static": {"jwt", func(config mConfig) {
			config["BoundIssuer"] = "https://legit.issuer.internal/"
			config["JWTValidationPubKeys"] = []string{pubKey}
		},
			"https://legit.issuer.internal/",
			""},
		"JWKS": {"jwt", func(config mConfig) {
			config["JWKSURL"] = oidcServer.Addr() + "/certs"
			config["JWKSCACert"] = oidcServer.CACert()
		},
			"https://legit.issuer.internal/",
			""},
		"oidc discovery": {"jwt", func(config mConfig) {
			config["OIDCDiscoveryURL"] = oidcServer.Addr()
			config["OIDCDiscoveryCACert"] = oidcServer.CACert()
		},
			oidcServer.Addr(),
			""},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			v := setup(t, tc.typ, tc.f)

			t.Run("OIDCAuthURL", func(t *testing.T) {
				_, err := v.OIDCAuthURL(
					context.Background(),
					"https://example.com",
					"client_nonce",
					map[string]string{"foo": "bar"},
					&acl.EnterpriseMeta{},
				)
				testutil.RequireErrorContains(t, err, `GetAuthCodeURL is incompatible with type "jwt"`)
			})

			t.Run("ClaimsFromAuthCode", func(t *testing.T) {
				_, _, _, err := v.OIDCCallback(
					context.Background(),
					"abc", "def",
					"client_nonce",
				)
				testutil.RequireErrorContains(t, err, `ClaimsFromAuthCode is incompatible with type "jwt"`)
			})
		})
	}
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
