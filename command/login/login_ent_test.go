//go:build consulent
// +build consulent

package login

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/ipaddr"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/go-cleanhttp"
	"github.com/hashicorp/go-uuid"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginCommand_Enterprise_oidc(t *testing.T) {
	t.Parallel()

	testDir := testutil.TempDir(t, "acl")
	defer os.RemoveAll(testDir)

	a := agent.NewTestAgent(t, `
	primary_datacenter = "dc1"
	acl {
		enabled = true
		tokens {
			master = "root"
		}
	}`)

	defer a.Shutdown()
	testrpc.WaitForLeader(t, a.RPC, "dc1")

	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	cases := map[string]struct {
		init          func(*oidcauthtest.Server)
		mangleRequest func(authURL *string)
		expectHTML    string
		expectError   string
	}{
		"success": {
			expectHTML: successHTML,
		},
		"provider login error - wrong code": {
			mangleRequest: func(authURL *string) {
				out, err := setQueryParam(*authURL, "state", "not_a_state")
				if err != nil {
					*authURL = "<ERROR: " + err.Error() + ">"
				} else {
					*authURL = out
				}
			},
			expectHTML:  errorHTML("Provider login failed.", "Expired or missing OAuth state."),
			expectError: "Provider login failed: Expired or missing OAuth state.",
		},
		"token verification failed - no id_token": {
			init: func(srv *oidcauthtest.Server) {
				srv.OmitIDTokens()
			},
			expectHTML:  errorHTML("Token verification failed.", "No id_token found in response."),
			expectError: "Token verification failed: No id_token found in response.",
		},
	}
	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			id, err := uuid.GenerateUUID()
			require.NoError(t, err)

			tokenSinkFile := filepath.Join(testDir, "test-"+id+".token")

			// spin up a fake oidc server
			oidcServer := startSSOTestServer(t)
			oidcServer.SetClientCreds("abc", "def")

			if tc.init != nil {
				tc.init(oidcServer)
			}

			// Setup a client suitable for following the redirect.
			var httpClient *http.Client
			{
				pool := x509.NewCertPool()
				require.True(t, pool.AppendCertsFromPEM([]byte(oidcServer.CACert())))
				transport := cleanhttp.DefaultTransport()
				transport.TLSClientConfig = &tls.Config{
					RootCAs: pool,
				}
				httpClient = &http.Client{Transport: transport}
			}

			// grab a port for the CLI to use
			ports := freeport.MustTake(1)
			defer freeport.Return(ports)

			listenAddr := ipaddr.FormatAddressPort("localhost", ports[0])

			method := &api.ACLAuthMethod{
				Namespace:   "foo",
				Name:        "oidc-" + id,
				Type:        "oidc",
				MaxTokenTTL: 5 * time.Minute,
				Config: map[string]interface{}{
					"JWTSupportedAlgs":    []string{"ES256"},
					"OIDCDiscoveryURL":    oidcServer.Addr(),
					"OIDCDiscoveryCACert": oidcServer.CACert(),
					"OIDCClientID":        "abc",
					"OIDCClientSecret":    "def",
					"AllowedRedirectURIs": []string{
						"http://" + listenAddr + "/oidc/callback",
					},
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
			_, _, err = client.ACL().AuthMethodCreate(
				method,
				&api.WriteOptions{Token: "root"},
			)
			require.NoError(t, err)

			oidcServer.SetAllowedRedirectURIs([]string{
				"http://" + listenAddr + "/oidc/callback",
			})

			_, _, err = client.ACL().BindingRuleCreate(&api.ACLBindingRule{
				Namespace:  "foo",
				AuthMethod: method.Name,
				BindType:   api.BindingRuleBindTypeService,
				BindName:   "test--${value.name}--${value.primary_org}",
				Selector:   "value.name == jeff2 and value.primary_org == engineering and foo in list.groups",
			},
				&api.WriteOptions{Token: "root"},
			)
			require.NoError(t, err)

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

			defer os.Remove(tokenSinkFile)
			ui := cli.NewMockUi()
			cmd := New(ui)
			cmd.testOpenChan = make(chan string, 1)
			cmd.sigintCh = make(chan os.Signal, 1) // we'll control this

			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)

			type result struct {
				code int
				err  error
			}

			visitedPageBody := make(chan string, 1)

			resultCh := make(chan result, 1)
			go func() {
				select {
				case <-ctx.Done():
				case authURL := <-cmd.testOpenChan:
					// Extract the nonce
					nonce, err := getQueryParam(authURL, "nonce")
					if err != nil {
						resultCh <- result{err: err}
						return
					}
					// set mock provider's expected code
					oidcServer.SetExpectedAuthCode("abc")
					oidcServer.SetExpectedAuthNonce(nonce)

					// set provider claims that will be returned by the mock server
					oidcServer.SetCustomClaims(sampleClaims(nonce))

					if tc.mangleRequest != nil {
						tc.mangleRequest(&authURL)
					}

					resp, err := httpClient.Get(authURL)
					if err != nil {
						resultCh <- result{err: err}
						return
					}
					if resp.Body == nil {
						resultCh <- result{err: errors.New("no body returned from GET")}
						return
					}
					defer resp.Body.Close()

					data, err := ioutil.ReadAll(resp.Body)
					if err != nil {
						resultCh <- result{err: err}
						return
					}

					visitedPageBody <- string(data)
				}
			}()

			go func() {
				args := []string{
					"-http-addr=" + a.HTTPAddr(),
					"-token=root",
					"-method", method.Name,
					"-type=oidc",
					"-token-sink-file", tokenSinkFile,
					"-namespace", "foo",
					"-oidc-callback-listen-addr", listenAddr,
				}

				code := cmd.Run(args)
				resultCh <- result{code: code}
			}()

			res := <-resultCh
			if res.err != nil {
				cmd.sigintCh <- os.Interrupt
				t.Fatalf("err: %v", err)
			} else {
				gotHTML := <-visitedPageBody
				if tc.expectError == "" {
					require.Equal(t, 0, res.code, "err: %s", ui.ErrorWriter.String())
					require.Empty(t, ui.ErrorWriter.String())
					require.Empty(t, ui.OutputWriter.String())
					assert.Equal(t, tc.expectHTML, gotHTML)

					raw, err := ioutil.ReadFile(tokenSinkFile)
					require.NoError(t, err)

					token := strings.TrimSpace(string(raw))
					require.Len(t, token, 36, "must be a valid uid: %s", token)
				} else {
					assert.Equal(t, 1, res.code, "err: %s", ui.ErrorWriter.String())
					assert.Contains(t, ui.ErrorWriter.String(), tc.expectError)
					assert.Empty(t, ui.OutputWriter.String())
					assert.Equal(t, tc.expectHTML, gotHTML)
				}
			}
		})
	}
}

func getQueryParam(inputURL, param string) (string, error) {
	m, err := url.ParseQuery(inputURL)
	if err != nil {
		return "", err
	}
	v, ok := m[param]
	if !ok {
		return "", fmt.Errorf("query param %q not found", param)
	}
	return v[0], nil
}

func deleteQueryParam(inputURL, param string) (string, error) {
	u, err := url.Parse(inputURL)
	if err != nil {
		return "", err
	}
	qv := u.Query()
	qv.Del(param)
	u.RawQuery = qv.Encode()

	return u.String(), nil
}

func setQueryParam(inputURL, param, value string) (string, error) {
	u, err := url.Parse(inputURL)
	if err != nil {
		return "", err
	}
	qv := u.Query()
	qv.Set(param, value)
	u.RawQuery = qv.Encode()

	return u.String(), nil
}
