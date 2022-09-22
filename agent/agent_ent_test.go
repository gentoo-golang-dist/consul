//go:build consulent
// +build consulent

package agent

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang/protobuf/jsonpb"
	"github.com/hashicorp/go-licensing/v3"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"
	"gopkg.in/square/go-jose.v2/jwt"
	"gotest.tools/v3/env"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/internal/go-sso/oidcauth/oidcauthtest"
	"github.com/hashicorp/consul/proto/pbautoconf"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

var (
	testingPublicKey  ed25519.PublicKey
	testingPrivateKey ed25519.PrivateKey

	allModules map[string]interface{} = map[string]interface{}{
		"modules": []string{
			"global-visibility-routing-scale",
			"governance-policy",
		},
	}
)

func init() {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	testingPublicKey = publicKey
	testingPrivateKey = privateKey
	additionalLicensePublicKey = testingPublicKey
}

func signLicense(t *testing.T, lic *licensing.License) string {
	t.Helper()
	signed, err := lic.SignedString(testingPrivateKey)
	require.NoError(t, err)
	return signed
}

func licenseAgent(t *testing.T, hcl string) *TestAgent {
	a := StartTestAgent(t, TestAgent{
		HCL: hcl,
		Overrides: `
			license_poll_base_time = "2s"
			license_poll_max_time = "2s"
			license_update_base_time = "1ms"
			license_update_max_time = "1ms"
		`,
	})
	t.Cleanup(func() { a.Shutdown() })
	return a
}

func genLicense(t *testing.T, duration time.Duration, evaluation bool, flags map[string]interface{}) string {
	t.Helper()
	now := time.Now()

	expiration := now.Add(duration)
	lic := &licensing.License{
		LicenseID:         "testing",
		CustomerID:        "testing",
		IssueTime:         now,
		StartTime:         now,
		ExpirationTime:    expiration,
		TerminationTime:   expiration.Add(time.Hour * 24),
		IgnoreTermination: !evaluation,
		Product:           "consul",
		InstallationID:    "*",
		Flags:             flags,
	}

	return signLicense(t, lic)
}

// The MSP tokens should be loaded from config into the internal token store
func TestAgent_loadTokens_Ent(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := licenseAgent(t, `
		acl = {
			enabled = true
			tokens = {
				managed_service_provider = [
					{
						accessor_id = "a", 
						secret_id = "fb0cee1f-2847-467c-99db-a897cff5fd4d"
					},
					{
						accessor_id = "b", 
						secret_id = "1046c8da-e166-4667-897a-aefb343db9db"
					}
				]
			}
		}

	`)
	defer a.Shutdown()

	t.Run("original-configuration", func(t *testing.T) {
		want := []structs.ServiceProviderToken{
			{
				SecretID:   "fb0cee1f-2847-467c-99db-a897cff5fd4d",
				AccessorID: "a",
			},
			{
				SecretID:   "1046c8da-e166-4667-897a-aefb343db9db",
				AccessorID: "b",
			},
		}
		got := a.tokens.ServiceProviderTokens()

		require.EqualValues(t, want, got)
	})
}

func TestAgent_MissingLicensing(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test not applicable for builds with builtin licensing")
	}

	clearEnvLicense(t)

	t.Run("server", func(t *testing.T) {
		a := TestAgent{}
		err := a.Start(t)
		require.Error(t, err)
		require.Contains(t, err.Error(), "server agents require a license to be loaded via the configuration")
	})

	t.Run("client-no-acls", func(t *testing.T) {
		a := TestAgent{HCL: "server = false bootstrap = false"}
		err := a.Start(t)
		require.Error(t, err)
		require.Contains(t, err.Error(), "client agents require an ACL token to be able to automatically retrieve the license")
	})

	t.Run("no-retry-join", func(t *testing.T) {
		a := TestAgent{HCL: `
			server = false 
			bootstrap = false 
			acl {
			   enabled = true
				tokens {
					initial_management = "0551863d-0918-4f36-943f-beede979f876"
					agent = "0551863d-0918-4f36-943f-beede979f876"
				}
			}
		`}
		err := a.Start(t)
		require.Error(t, err)
		require.Contains(t, err.Error(), "client agents require start_join or retry_join configuration to be able to automatically retrieve the license from the servers")
	})
}

func TestAgent_LicenseTerminationBehavior(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test not applicable for builds with builtin licensing")
	}

	_, licensePath := moveLicenseToTempDir(t)

	// Prod license that is post termination, with no build date, should continue to work
	prodLic := genLicense(t, -time.Hour*25, false, allModules)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(prodLic), 0600))

	t.Run("server", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`license_path = "%s"`, licensePath)}
		err := a.Start(t)
		require.NoError(t, err)
	})

	t.Run("client", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`server = false bootstrap = false license_path="%s"`, licensePath)}
		err := a.Start(t)
		require.NoError(t, err)
	})

	// Eval license that is post termination should not work
	evalLic := genLicense(t, -time.Hour*25, true, allModules)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(evalLic), 0600))

	t.Run("server", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`license_path = "%s"`, licensePath)}
		err := a.Start(t)
		require.Error(t, err)
	})

	t.Run("client", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`server = false bootstrap = false license_path="%s"`, licensePath)}
		err := a.Start(t)
		require.Error(t, err)
	})

	// Eval license that is post-expiration and pre-termination (0h > duration > -24h) should work
	evalLic2 := genLicense(t, -time.Hour*12, true, allModules)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(evalLic2), 0600))

	t.Run("server", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`license_path = "%s"`, licensePath)}
		err := a.Start(t)
		require.NoError(t, err)
	})

	t.Run("client", func(t *testing.T) {
		a := TestAgent{HCL: fmt.Sprintf(`server = false bootstrap = false license_path="%s"`, licensePath)}
		err := a.Start(t)
		require.NoError(t, err)
	})
}

func TestAgent_LicenseRetrieval(t *testing.T) {
	// create the test server
	srv := licenseAgent(t, TestACLConfigWithParams(nil))

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	clientConfig := fmt.Sprintf(`
		server = false
		bootstrap = false
		retry_join = ["127.0.0.1:%d"]
		ports {
			server = %d
		}
		%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil))

	// clearing the env license needs to happen after creating the server
	// so that it picks up the license
	clearEnvLicense(t)

	// create the test client
	client := licenseAgent(t, clientConfig)
	require.NotNil(t, client)
	testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	if licensemanager.BuiltinLicense {
		// trigger an immediate retrieval of the license
		client.baseDeps.LicenseUpdateCh <- ""
	}

	srvLic, _ := srv.baseDeps.LicenseManager.SignedLicense()
	retry.Run(t, func(r *retry.R) {
		clientLic, _ := client.baseDeps.LicenseManager.SignedLicense()
		require.Equal(r, srvLic, clientLic)
	})
}

func TestLicenseReload_BuiltinBinary_Server_BuiltinLicense_NoConfig(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	clearEnvLicense(t)

	a := licenseAgent(t, "")

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	signed, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)

	// now that the test agent is up we need to issue a reload. As we are not specifying
	// a license and this is a server this should be a noop.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	signed2, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)
	require.Equal(t, signed, signed2)
}

func TestLicenseReload_BuiltinBinary_Client_BuiltinLicense_NoConfig(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	clearEnvLicense(t)

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	_, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)
	// we should be running the license sync routine but it shouldn't be finding
	// much due to the server also using a builtin license
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))

	// reloading the license without changing anything should be a noop for clients
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	_, builtin = a.baseDeps.LicenseManager.SignedLicense()
	// this just ensures that we are still using the builtin license
	require.True(t, builtin)
	// this ensures that the license sying routine is still active.
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_BuiltinBinary_Server_BuiltinLicense_Config(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	original, licensePath := moveLicenseToTempDir(t)

	a := licenseAgent(t, "")

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	_, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)

	// The reload is issued with now specifying a license via config. Therefore
	// the builtin license should be overwritten with the real license.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	signed, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.False(t, builtin)
	require.Equal(t, original, signed)
}

func TestLicenseReload_BuiltinBinary_Client_BuiltinLicense_Config(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	original, licensePath := moveLicenseToTempDir(t)

	// bring up a server for the client to use
	srv := licenseAgent(t, "")
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1")

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	_, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)
	// The client/server are not utilizing ACLs so the sync routine should
	// not be running now.
	require.False(t, a.routineManager.IsRunning(licenseSyncRoutineName))

	// reloading the license with specifying a license via config should
	// cause the client agent to use the config based license instead
	// of its own builtin license
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	signed, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this ensures we are using the real license from the config
	require.Equal(t, original, signed)
}

func TestLicenseReload_BuiltinBinary_Server_ConfigLicense_NoConfig(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	original, licensePath := moveLicenseToTempDir(t)

	a := licenseAgent(t, fmt.Sprintf(`license_path = "%s"`, licensePath))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1")

	signed, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.False(t, builtin)
	require.Equal(t, original, signed)

	// Reload with removing the license should reset the license
	// back to the builtin
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	_, builtin = a.baseDeps.LicenseManager.SignedLicense()
	require.True(t, builtin)
}

func TestLicenseReload_BuiltinBinary_Client_ConfigLicense_NoConfig(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// now that the server should have the real license we move it to a temp dir
	original, licensePath := moveLicenseToTempDir(t)

	// overwrite the on disk license with a custom one
	signed := genLicense(t, time.Hour, false, allModules)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed), 0600))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	license_path = "%s"
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, licensePath, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	stored, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.False(t, builtin)
	require.Equal(t, signed, stored)
	require.False(t, a.routineManager.IsRunning(licenseSyncRoutineName))

	// reloading the license and removing the config based license should
	// transition us back to the builtin license and also enable the license
	// sync routine.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	stored, builtin = a.baseDeps.LicenseManager.SignedLicense()
	// one of two conditions might hold, either we are still using
	// the builtin license or we got "unlucky" and the sync routine
	// polling interval we determined  was basically 0 after randomization
	// within the range. If that happens we will have successfully pulled
	// the original real license from the servers
	require.True(t, builtin || stored == original)
	// this ensures that the license sying routine is now active.
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_BuiltinBinary_Client_AutoLicense_NoConfig(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// now that the server should have the real license we move it to a temp dir
	original, _ := moveLicenseToTempDir(t)

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// trigger the license update to happen more quickly
	a.baseDeps.LicenseUpdateCh <- ""

	// triggering the license update chan should result
	// in the license being polled within 1ms
	time.Sleep(100 * time.Millisecond)

	retry.Run(t, func(r *retry.R) {
		// ensure we got the servers license applied
		stored, builtin := a.baseDeps.LicenseManager.SignedLicense()
		// ensure that we pulled down the real license from the server
		require.False(r, builtin)
		require.Equal(r, original, stored)
		require.True(r, a.routineManager.IsRunning(licenseSyncRoutineName))
	})

	// reloading the license without any change shouldn't result in
	// any change. It should be a noop
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	stored, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.False(t, builtin)
	require.Equal(t, original, stored)
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_BuiltinBinary_Client_AutoLicense_Config(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test is only applicable for builds with a builtin license")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// now that the server should have the real license we move it to a temp dir
	original, licensePath := moveLicenseToTempDir(t)

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// trigger the license update to happen more quickly
	a.baseDeps.LicenseUpdateCh <- ""

	// triggering the license update chan should result
	// in the license being polled within 1ms
	time.Sleep(100 * time.Millisecond)

	retry.Run(t, func(r *retry.R) {
		// ensure we got the servers license applied
		stored, builtin := a.baseDeps.LicenseManager.SignedLicense()
		require.False(r, builtin)
		require.Equal(r, original, stored)
		require.True(r, a.routineManager.IsRunning(licenseSyncRoutineName))
	})

	// now write a new license to disk
	signed := genLicense(t, time.Hour, false, allModules)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed), 0600))

	// reloading the license with now specifying a license via config should
	// result in the config license being applied and the sync routine stopped
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	stored, builtin := a.baseDeps.LicenseManager.SignedLicense()
	require.False(t, builtin)
	require.Equal(t, signed, stored)
	require.False(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_Server_ConfigLicense_NoConfig(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	original, licensePath := moveLicenseToTempDir(t)

	a := licenseAgent(t, fmt.Sprintf(`
	license_path = "%s"
	%s
	`, licensePath, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	signed, _ := a.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, original, signed)
	require.False(t, a.routineManager.IsRunning(licenseSyncRoutineName))

	// now that the test agent is up we need to rewrite the license and reload the config
	// specifically here we are unsetting the license to force a licensing error because
	// servers must be licensed via the config.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.Error(t, err)
	require.Equal(t, err, serverLicenseRequiredErr)
}

func TestLicenseReload_Server_ConfigLicense_Config(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	_, licensePath := moveLicenseToTempDir(t)

	signed := genLicense(t, time.Hour, false, allModules)

	a := licenseAgent(t, fmt.Sprintf(`
	license_path = "%s"
	%s
	`, licensePath, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// now overwrite the license we put on disk
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed), 0600))

	// now that the test agent is up we need to rewrite the license and reload the config
	// specifically here we are unsetting the license to force a licensing error because
	// servers must be licensed via the config.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	stored, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this just ensures that the newly generated license is the one currently in use now
	require.Equal(t, signed, stored)
}

func TestLicenseReload_Client_ConfigLicense_NoConfig(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	original, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, false, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed1), 0600))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	license_path = "%s"
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, licensePath, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	initSigned, _ := a.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, signed1, initSigned)

	// we are removing the license path configuration during this reload. This should
	// cause the client agent to pretty immediately retrieve the servers license and
	// start the license monitor
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	stored, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this just ensures that the servers license was retrieved and is now in use
	require.Equal(t, original, stored)
	// this ensures that the license sying routine is now active.
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_Client_ConfigLicense_NoConfig_NotJoined(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	_, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, false, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed1), 0600))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	license_path = "%s"
	%s
	`, licensePath, TestACLConfigWithParams(nil)))

	// we are removing the license path configuration during this reload. This should
	// cause an error because we are not connected to any servers.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.Equal(t, clientNotConnectedToServersErr, err)
}

func TestLicenseReload_Client_ConfigLicense_Config(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	_, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, false, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed1), 0600))

	signed2 := genLicense(t, time.Hour, false, allModules)

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	license_path = "%s"
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, licensePath, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	initSigned, _ := a.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, signed1, initSigned)

	// now overwrite the license we put on disk
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed2), 0600))

	// now that the test agent is up we need to reload the license. The only
	// parts of the config that are reloadable are the license path. From there
	// we will load the license from that path or the env.
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	stored, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this just ensures that the newly generated license is the one currently in use now
	require.Equal(t, signed2, stored)
}

func TestLicenseReload_Client_AutoLicense_NoConfig(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	original, _ := moveLicenseToTempDir(t)

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	initSigned, _ := a.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, original, initSigned)
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))

	// we had no license path/env setup before and still don't this should be a noop
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: "",
		},
	})

	require.NoError(t, err)
	stored, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this just ensures that the servers license was retrieved and is now in use
	require.Equal(t, original, stored)
	// this ensures that the license sying routine is now active.
	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_Client_AutoLicense_Config(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	// bring up a server for the client to use
	srv := licenseAgent(t, TestACLConfigWithParams(nil))
	defer srv.Shutdown()
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	original, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, false, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed1), 0600))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
	// We have to run this in a retry because we allow the system to come
	// up with the builtin license and it should quickly retrieve the
	// servers license
	retry.Run(t, func(r *retry.R) {
		initSigned, _ := a.baseDeps.LicenseManager.SignedLicense()
		require.Equal(r, original, initSigned)
	})

	// we had no license path/env setup before and still don't this should be a noop
	err := a.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	stored, _ := a.baseDeps.LicenseManager.SignedLicense()
	// this ensures that the license from config took precedence over
	// the auto-retrieved license
	require.Equal(t, signed1, stored)
	// this ensures that we stopped the license sync routine
	require.False(t, a.routineManager.IsRunning(licenseSyncRoutineName))
}

func TestLicenseReload_Client_AutoLicense_SerfNotifications(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test is only applicable to builds that don't have builtin licenses")
	}

	original, licensePath := moveLicenseToTempDir(t)

	// bring up a server for the client to use
	srv := licenseAgent(t, fmt.Sprintf(`
	license_path = "%s"
	%s
	`, licensePath, TestACLConfigWithParams(nil)))
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// ensure the server is using the right license
	signed, _ := srv.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, original, signed)

	// generate an update for the license
	updateSigned := genLicense(t, time.Hour, false, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(updateSigned), 0600))

	// start the client agent, it should retrieve its license from the servers
	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	require.True(t, a.routineManager.IsRunning(licenseSyncRoutineName))
	initSigned, _ := a.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, original, initSigned)

	// reload the license on the server - this should cause a serf notification to
	// be emitted with the license
	err := srv.reloadLicense(&config.RuntimeConfig{
		EnterpriseRuntimeConfig: config.EnterpriseRuntimeConfig{
			LicensePath: licensePath,
		},
	})

	require.NoError(t, err)
	retry.Run(t, func(r *retry.R) {
		stored, _ := a.baseDeps.LicenseManager.SignedLicense()
		// ensure that we got the updated license
		require.Equal(r, updateSigned, stored)
	})
}

func moveLicenseToTempDir(t *testing.T) (string, string) {
	dir := t.TempDir()
	licFile := filepath.Join(dir, "test.lic")

	// load the real license from the environment
	signed, err := licensemanager.LoadLicense("")
	require.NoError(t, err)

	require.NoError(t, ioutil.WriteFile(licFile, []byte(signed), 0600))

	// clear the license from the env for the remainder of the test
	clearEnvLicense(t)

	return signed, licFile
}

// clearEnvLicense is used to unset all the environment variables
// containing the license. If you use this helper then your test
// CANNOT be parallelized as it will impact other test agents.
func clearEnvLicense(t *testing.T) {
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", "")
}

// This is a mirror of a similar test in agent/consul/server_ent_test.go
//
// TestServer_Enterprise_JoinLAN_SerfAllowedCIDRs test that IPs might be
// blocked with Serf.
//
// To run properly, this test requires to be able to bind and have access on
// 127.0.1.1 which is the case for most Linux machines and Windows, so Unit
// test will run in the CI.
//
// To run it on Mac OS, please run this command first, otherwise the test will
// be skipped: `sudo ifconfig lo0 alias 127.0.1.1 up`
func TestServer_Enterprise_JoinLAN_SerfAllowedCIDRs(t *testing.T) {
	// This test is just here to test segments and partitions
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	const targetAddr = "127.0.1.1"

	maybeSkipEntTest(t)
	skipIfCannotBindToIP(t, targetAddr)

	// Deliberately not choosing t.Parallel() here because this test uses so
	// many ports.

	segPort := freeport.GetOne(t)

	// 1 server, 2 partitioned clients, and 2 segment clients
	s1 := StartTestAgent(t, TestAgent{Name: "server", HCL: fmt.Sprintf(`
		node_name = "server"
		bootstrap = true
		bootstrap_expect = 1
		server = true
		serf_lan_allowed_cidrs = ["127.0.0.1/32"]
		segments = [{ name = "alpha" port = %d }]
	`, segPort)})
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	var (
		serverAddrLAN          = fmt.Sprintf("127.0.0.1:%d", s1.Config.SerfPortLAN)
		serverAddrAlphaSegment = fmt.Sprintf("127.0.0.1:%d", segPort)
	)

	// create partition
	_, err := upsertTestPartition(s1.rpcClientPartitions, "", "foo", nil)
	require.NoError(t, err)

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := s1.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 2)
	})

	// create partition clients
	foo1 := StartTestAgent(t, TestAgent{Name: "client-foo1", HCL: fmt.Sprintf(`
		node_name = "client-foo1"
		bind_addr = %[1]q
		advertise_addr = %[1]q
		client_addr = %[1]q
		server = false
		bootstrap = false
		partition = "foo"
	`, targetAddr)}) // can't join
	defer foo1.Shutdown()
	foo2 := StartTestAgent(t, TestAgent{Name: "client-foo1", HCL: `
		node_name = "client-foo2"
		server = false
		bootstrap = false
		partition = "foo"
		serf_lan_allowed_cidrs = ["127.0.0.1/32"]
	`})
	defer foo2.Shutdown()

	// create segment clients
	alpha1 := StartTestAgent(t, TestAgent{Name: "client-alpha1", HCL: fmt.Sprintf(`
		node_name = "client-alpha1"
		bind_addr = %[1]q
		advertise_addr = %[1]q
		client_addr = %[1]q
		server = false
		bootstrap = false
		segment = "alpha"
	`, targetAddr)}) // can't join
	defer alpha1.Shutdown()
	alpha2 := StartTestAgent(t, TestAgent{Name: "client-alpha2", HCL: `
		node_name = "client-alpha2"
		server = false
		bootstrap = false
		segment = "alpha"
		serf_lan_allowed_cidrs = ["127.0.0.1/32"]
	`})
	defer alpha2.Shutdown()

	// just join the twos
	_, err = foo2.JoinLAN([]string{serverAddrLAN}, &acl.EnterpriseMeta{Partition: "foo"})
	require.NoError(t, err)
	_, err = alpha2.JoinLAN([]string{serverAddrAlphaSegment}, nil)
	require.NoError(t, err)

	var (
		nodeServer1      = "default/" + s1.config.NodeName
		nodeClientFoo1   = "foo/" + foo1.config.NodeName
		nodeClientFoo2   = "foo/" + foo2.config.NodeName
		nodeClientAlpha1 = "default/" + alpha1.config.NodeName
		nodeClientAlpha2 = "default/" + alpha2.config.NodeName
	)

	serfMemberPartitionOrDefault := func(member serf.Member) string {
		return acl.PartitionOrDefault(member.Tags["ap"])
	}
	serfMembersToStringSlice := func(members []serf.Member) []string {
		var out []string
		for _, m := range members {
			part := serfMemberPartitionOrDefault(m)
			out = append(out, part+"/"+m.Name)
		}
		return out
	}
	elemMatch := func(t *testing.T, expect []string, got []serf.Member) {
		t.Helper()
		require.ElementsMatch(t, expect, serfMembersToStringSlice(got))
	}

	// Try to join the two stragglers
	t.Run("partition join should be blocked", func(t *testing.T) {
		// Joining should be fine
		_, err := foo1.JoinLAN([]string{serverAddrLAN}, &acl.EnterpriseMeta{Partition: "foo"})
		require.NoError(t, err)
		// But membership is blocked if you go and take a peek on the server.
		t.Run("membership from the server", func(t *testing.T) {
			found, err := s1.LANMembers(consul.LANMemberFilter{Partition: "foo"})
			require.NoError(t, err)
			elemMatch(t, []string{nodeServer1, nodeClientFoo2}, found)
		})
		t.Run("membership from the good client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo2}, foo2.LANMembersInAgentPartition())
		})
		t.Run("membership from the bad client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientFoo1, nodeClientFoo2}, foo1.LANMembersInAgentPartition())
		})
	})

	t.Run("segment join should be blocked", func(t *testing.T) {
		// Joining should be fine
		_, err := alpha1.JoinLAN([]string{serverAddrAlphaSegment}, nil)
		require.NoError(t, err)
		// But membership is blocked if you go and take a peek on the server.
		t.Run("membership from the server", func(t *testing.T) {
			found, err := s1.LANMembers(consul.LANMemberFilter{Segment: "alpha"})
			require.NoError(t, err)
			elemMatch(t, []string{nodeServer1, nodeClientAlpha2}, found)
		})
		t.Run("membership from the good client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha2}, alpha2.LANMembersInAgentPartition())
		})
		t.Run("membership from the bad client", func(t *testing.T) {
			elemMatch(t, []string{nodeServer1, nodeClientAlpha1, nodeClientAlpha2}, alpha1.LANMembersInAgentPartition())
		})
	})
}

func skipIfCannotBindToIP(t *testing.T, ip string) {
	l, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Skipf("Cannot bind on %s, to run on Mac OS: `sudo ifconfig lo0 alias %s up`", ip, ip)
	}
	l.Close()
}

func TestAgent_loadServices_purgePersistedFromWrongPartition(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	run := func(t *testing.T, serviceManagerEnabled bool) {
		extraHCL := "enable_central_service_config = false"
		if serviceManagerEnabled {
			extraHCL = "enable_central_service_config = true"
		}

		srv := NewTestAgent(t, `
			server = true
			bootstrap = true
		`+extraHCL)
		defer srv.Shutdown()
		testrpc.WaitForLeader(t, srv.RPC, "dc1")

		// insert partitions
		_, err := upsertTestPartition(srv.rpcClientPartitions, "", "foo", nil)
		require.NoError(t, err)
		_, err = upsertTestPartition(srv.rpcClientPartitions, "", "bar", nil)
		require.NoError(t, err)

		// need to wait until server spins up the partitioned serf instance
		retry.Run(t, func(r *retry.R) {
			parts, err := srv.ListSerfPartitions()
			require.NoError(r, err)
			require.Len(r, parts, 3)
		})

		a := StartTestAgent(t, TestAgent{HCL: `
			server = false
			bootstrap = false
			partition = "foo"
		` + extraHCL})
		defer a.Shutdown()

		_, err = a.JoinLAN([]string{
			fmt.Sprintf("127.0.0.1:%d", srv.Config.SerfPortLAN),
		}, &acl.EnterpriseMeta{Partition: "foo"})
		require.NoError(t, err)

		testrpc.WaitForLeader(t, a.RPC, "dc1")
		testrpc.WaitForTestAgent(t, a.RPC, "dc1")

		entMeta := &acl.EnterpriseMeta{
			Partition: "foo",
			Namespace: pbnamespace.DefaultName,
		}

		{
			args := &structs.ServiceDefinition{
				ID:             "web",
				Name:           "web",
				Port:           8000,
				EnterpriseMeta: *entMeta,
				Connect: &structs.ServiceConnect{
					SidecarService: &structs.ServiceDefinition{},
				},
				Checks: []*structs.CheckType{{
					CheckID: types.CheckID("web-check"),
					Name:    "web-check",
					TTL:     15 * time.Second,
					Status:  api.HealthPassing,
				}},
			}
			req, err := http.NewRequest("PUT", "/v1/agent/service/register", jsonReader(args))
			require.NoError(t, err)
			resp := httptest.NewRecorder()
			a.srv.h.ServeHTTP(resp, req)
			require.Equal(t, http.StatusOK, resp.Code)
		}

		a.Shutdown()

		var (
			svcID                = structs.NewServiceID("web", entMeta)
			proxySidecarID       = structs.NewServiceID("web-sidecar-proxy", entMeta)
			checkID              = structs.NewCheckID("web-check", entMeta)
			proxySidecarCheckID1 = structs.NewCheckID("service:web-sidecar-proxy:1", entMeta)
			proxySidecarCheckID2 = structs.NewCheckID("service:web-sidecar-proxy:2", entMeta)

			mainServiceFile          = filepath.Join(a.Config.DataDir, servicesDir, svcID.StringHashSHA256())
			mainServiceConfigFile    = filepath.Join(a.Config.DataDir, serviceConfigDir, svcID.StringHashSHA256())
			sidecarServiceFile       = filepath.Join(a.Config.DataDir, servicesDir, proxySidecarID.StringHashSHA256())
			sidecarServiceConfigFile = filepath.Join(a.Config.DataDir, serviceConfigDir, proxySidecarID.StringHashSHA256())
			mainCheckFile            = filepath.Join(a.config.DataDir, checksDir, checkID.StringHashSHA256())
			sidecarCheckFile1        = filepath.Join(a.config.DataDir, checksDir, proxySidecarCheckID1.StringHashSHA256())
			sidecarCheckFile2        = filepath.Join(a.config.DataDir, checksDir, proxySidecarCheckID2.StringHashSHA256())
		)

		// verify appropriate files exist or do not exist
		require.FileExists(t, mainServiceFile)
		require.NoFileExists(t, mainServiceConfigFile, "service manager doesn't touch this")
		require.FileExists(t, sidecarServiceFile)
		if serviceManagerEnabled {
			require.FileExists(t, sidecarServiceConfigFile)
		} else {
			require.NoFileExists(t, sidecarServiceConfigFile)
		}
		require.FileExists(t, mainCheckFile)
		require.FileExists(t, sidecarCheckFile1)
		require.FileExists(t, sidecarCheckFile2)

		// Should NOT load it back during later start
		a2 := StartTestAgent(t, TestAgent{HCL: `
			server = false
			bootstrap = false
			partition = "bar"
		` + extraHCL, DataDir: a.DataDir})
		defer a2.Shutdown()

		_, err = a2.JoinLAN([]string{
			fmt.Sprintf("127.0.0.1:%d", srv.Config.SerfPortLAN),
		}, &acl.EnterpriseMeta{Partition: "bar"})
		require.NoError(t, err)

		testrpc.WaitForLeader(t, a2.RPC, "dc1")
		testrpc.WaitForTestAgent(t, a2.RPC, "dc1")

		all := a2.State.AllServices()
		require.Len(t, all, 0)

		// verify appropriate files exist or do not exist
		require.NoFileExists(t, mainServiceFile)
		require.NoFileExists(t, mainServiceConfigFile)
		require.NoFileExists(t, sidecarServiceFile)
		require.NoFileExists(t, sidecarServiceConfigFile)
		require.NoFileExists(t, mainCheckFile)
		require.NoFileExists(t, sidecarCheckFile1)
		require.NoFileExists(t, sidecarCheckFile2)
	}

	t.Run("normal", func(t *testing.T) {
		run(t, false)
	})
	t.Run("service manager", func(t *testing.T) {
		run(t, true)
	})
}

func TestAutoConfig_Integration_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// eventually this test should really live with integration tests
	// the goal here is to have one test server and another test client
	// spin up both agents and allow the server to authorize the auto config
	// request and then see the client joined. Finally we force a CA roots
	// update and wait to see that the agents TLS certificate gets updated.

	cfgDir := testutil.TempDir(t, "auto-config")

	// write some test TLS certificates out to the cfg dir
	cert, key, cacert, err := testTLSCertificates("server.dc1.consul")
	require.NoError(t, err)

	certFile := filepath.Join(cfgDir, "cert.pem")
	caFile := filepath.Join(cfgDir, "cacert.pem")
	keyFile := filepath.Join(cfgDir, "key.pem")

	require.NoError(t, ioutil.WriteFile(certFile, []byte(cert), 0600))
	require.NoError(t, ioutil.WriteFile(caFile, []byte(cacert), 0600))
	require.NoError(t, ioutil.WriteFile(keyFile, []byte(key), 0600))

	// generate a gossip key
	gossipKey := make([]byte, 32)
	n, err := rand.Read(gossipKey)
	require.NoError(t, err)
	require.Equal(t, 32, n)
	gossipKeyEncoded := base64.StdEncoding.EncodeToString(gossipKey)

	// generate the JWT signing keys
	pub, priv, err := oidcauthtest.GenerateKey()
	require.NoError(t, err)

	hclConfig := TestACLConfigWithParams(nil) + `
		encrypt = "` + gossipKeyEncoded + `"
		encrypt_verify_incoming = true
		encrypt_verify_outgoing = true
		verify_incoming = true
		verify_outgoing = true
		verify_server_hostname = true
		ca_file = "` + caFile + `"
		cert_file = "` + certFile + `"
		key_file = "` + keyFile + `"
		connect { enabled = true }
		auto_config {
			authorization {
				enabled = true
				static {
					claim_mappings = {
						consul_node_name = "node"
						consul_partition = "partition"
					}
					claim_assertions = [
						"value.node == \"${node}\"",
						"value.partition == \"${partition}\"",
					]
					bound_issuer = "consul"
					bound_audiences = [
						"consul"
					]
					jwt_validation_pub_keys = ["` + strings.ReplaceAll(pub, "\n", "\\n") + `"]
				}
			}
		}
	`

	srv := StartTestAgent(t, TestAgent{Name: "TestAgent-Server", HCL: hclConfig})
	defer srv.Shutdown()

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// create partitions
	for _, name := range []string{"ap1", "ap2"} {
		_, err = upsertTestPartition(srv.rpcClientPartitions, TestDefaultInitialManagementToken, name, nil)
		require.NoError(t, err)
	}

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := srv.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 3)
	})

	testutil.RunStep(t, "JWT that doesn't match the agent config partition should fail", func(t *testing.T) {
		// sign a JWT token
		now := time.Now()
		token, err := oidcauthtest.SignJWT(priv, jwt.Claims{
			Subject:   "consul",
			Issuer:    "consul",
			Audience:  jwt.Audience{"consul"},
			NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Second)),
			Expiry:    jwt.NewNumericDate(now.Add(5 * time.Minute)),
		}, map[string]interface{}{
			"consul_node_name": "test-client",
			"consul_partition": "ap1",
		})
		require.NoError(t, err)

		pr, pw := io.Pipe()
		defer pw.Close()

		detectedFailure := make(chan struct{})
		go func() {
			scan := bufio.NewScanner(pr)
			found := false
			for scan.Scan() {
				line := scan.Text()
				if !found && strings.Contains(line, `Permission denied: Failed JWT claim assertion`) {
					close(detectedFailure)
					found = true
				}
			}
		}()

		client := &TestAgent{Name: "test-client",
			LogOutput: io.MultiWriter(pw, os.Stderr),
			Overrides: `
			connect {
				test_ca_leaf_root_change_spread = "1ns"
			}
		`,
			HCL: `
			bootstrap = false
			server = false
			ca_file = "` + caFile + `"
			verify_outgoing = true
			verify_server_hostname = true
			node_name = "test-client"
			partition = "ap2"
			ports {
				server = ` + strconv.Itoa(srv.Config.RPCBindAddr.Port) + `
			}
			auto_config {
				enabled = true
				intro_token = "` + token + `"
				server_addresses = ["` + srv.Config.RPCBindAddr.String() + `"]
			}`,
		}

		errorCh := make(chan error, 1)
		go func() {
			defer client.Shutdown()
			errorCh <- client.Start(t)
		}()

		select {
		case <-time.After(100 * time.Millisecond):
			t.Fatalf("the bad JWT still appears to have worked or is otherwise failing differently")
		case err := <-errorCh:
			if err == nil {
				t.Fatalf("client start completed successfully with bad JWT")
			} else {
				t.Fatalf("client start completed in error with bad JWT: %v", err)
			}
		case <-detectedFailure:
			// yay, it properly failed
			//
			// example long form error:
			// [ERROR] agent.auto_config: AutoConfig.InitialConfiguration RPC failed: addr=127.0.0.1:29506 error="rpcinsecure error making call: Permission denied: Failed JWT claim assertion"
		}
	})

	testutil.RunStep(t, "good JWT", func(t *testing.T) {
		// sign a JWT token
		now := time.Now()
		token, err := oidcauthtest.SignJWT(priv, jwt.Claims{
			Subject:   "consul",
			Issuer:    "consul",
			Audience:  jwt.Audience{"consul"},
			NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Second)),
			Expiry:    jwt.NewNumericDate(now.Add(5 * time.Minute)),
		}, map[string]interface{}{
			"consul_node_name": "test-client",
			"consul_partition": "ap1",
		})
		require.NoError(t, err)

		client := StartTestAgent(t, TestAgent{Name: "test-client",
			Overrides: `
			connect {
				test_ca_leaf_root_change_spread = "1ns"
			}
		`,
			HCL: `
			bootstrap = false
			server = false
			ca_file = "` + caFile + `"
			verify_outgoing = true
			verify_server_hostname = true
			node_name = "test-client"
			partition = "ap1"
			ports {
				server = ` + strconv.Itoa(srv.Config.RPCBindAddr.Port) + `
			}
			auto_config {
				enabled = true
				intro_token = "` + token + `"
				server_addresses = ["` + srv.Config.RPCBindAddr.String() + `"]
			}`,
		})

		defer client.Shutdown()

		retry.Run(t, func(r *retry.R) {
			require.NotNil(r, client.Agent.tlsConfigurator.Cert())
		})

		// when this is successful we managed to get the gossip key and serf addresses to bind to
		// and then connect. Additionally we would have to have certificates or else the
		// verify_incoming config on the server would not let it work.
		testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

		// spot check that we now have an ACL token
		require.NotEmpty(t, client.tokens.AgentToken())

		// grab the existing cert
		cert1 := client.Agent.tlsConfigurator.Cert()
		require.NotNil(t, cert1)

		// force a roots rotation by updating the CA config
		t.Logf("Forcing roots rotation on the server")
		ca := connect.TestCA(t, nil)
		req := &structs.CARequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
			Config: &structs.CAConfiguration{
				Provider: "consul",
				Config: map[string]interface{}{
					"LeafCertTTL":         "1h",
					"PrivateKey":          ca.SigningKey,
					"RootCert":            ca.RootCert,
					"IntermediateCertTTL": "3h",
				},
			},
		}
		var reply interface{}
		require.NoError(t, srv.RPC("ConnectCA.ConfigurationSet", &req, &reply))

		// ensure that a new cert gets generated and pushed into the TLS configurator
		retry.Run(t, func(r *retry.R) {
			require.NotEqual(r, cert1, client.Agent.tlsConfigurator.Cert())

			// check that the on disk certs match expectations
			data, err := ioutil.ReadFile(filepath.Join(client.DataDir, "auto-config.json"))
			require.NoError(r, err)
			rdr := strings.NewReader(string(data))

			var resp pbautoconf.AutoConfigResponse
			pbUnmarshaler := &jsonpb.Unmarshaler{
				AllowUnknownFields: false,
			}
			require.NoError(r, pbUnmarshaler.Unmarshal(rdr, &resp), "data: %s", data)

			actual, err := tls.X509KeyPair([]byte(resp.Certificate.CertPEM), []byte(resp.Certificate.PrivateKeyPEM))
			require.NoError(r, err)
			require.Equal(r, client.Agent.tlsConfigurator.Cert(), &actual)
		})
	})
}

func TestAutoConfig_Integration_Segments(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// eventually this test should really live with integration tests
	// the goal here is to have one test server and another test client
	// spin up both agents and allow the server to authorize the auto config
	// request and then see the client joined. Finally we force a CA roots
	// update and wait to see that the agents TLS certificate gets updated.

	cfgDir := testutil.TempDir(t, "auto-config")

	// write some test TLS certificates out to the cfg dir
	cert, key, cacert, err := testTLSCertificates("server.dc1.consul")
	require.NoError(t, err)

	certFile := filepath.Join(cfgDir, "cert.pem")
	caFile := filepath.Join(cfgDir, "cacert.pem")
	keyFile := filepath.Join(cfgDir, "key.pem")

	require.NoError(t, ioutil.WriteFile(certFile, []byte(cert), 0600))
	require.NoError(t, ioutil.WriteFile(caFile, []byte(cacert), 0600))
	require.NoError(t, ioutil.WriteFile(keyFile, []byte(key), 0600))

	// generate a gossip key
	gossipKey := make([]byte, 32)
	n, err := rand.Read(gossipKey)
	require.NoError(t, err)
	require.Equal(t, 32, n)
	gossipKeyEncoded := base64.StdEncoding.EncodeToString(gossipKey)

	// generate the JWT signing keys
	pub, priv, err := oidcauthtest.GenerateKey()
	require.NoError(t, err)

	segPorts := freeport.GetN(t, 2)

	hclConfig := TestACLConfigWithParams(nil) + `
		encrypt = "` + gossipKeyEncoded + `"
		encrypt_verify_incoming = true
		encrypt_verify_outgoing = true
		verify_incoming = true
		verify_outgoing = true
		verify_server_hostname = true
		ca_file = "` + caFile + `"
		cert_file = "` + certFile + `"
		key_file = "` + keyFile + `"
		connect { enabled = true }
		auto_config {
			authorization {
				enabled = true
				static {
					claim_mappings = {
						consul_node_name = "node"
						consul_segment = "segment"
					}
					claim_assertions = [
						"value.node == \"${node}\"",
						"value.segment == \"${segment}\"",
					]
					bound_issuer = "consul"
					bound_audiences = [
						"consul"
					]
					jwt_validation_pub_keys = ["` + strings.ReplaceAll(pub, "\n", "\\n") + `"]
				}
			}
		}
	` + fmt.Sprintf(` segments = [
			{ name = "alpha" port = %d },
			{ name = "beta" port = %d },
		] `, segPorts[0], segPorts[1])

	srv := StartTestAgent(t, TestAgent{Name: "TestAgent-Server", HCL: hclConfig})
	defer srv.Shutdown()

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	testutil.RunStep(t, "JWT that doesn't match the agent config partition should fail", func(t *testing.T) {
		// sign a JWT token
		now := time.Now()
		token, err := oidcauthtest.SignJWT(priv, jwt.Claims{
			Subject:   "consul",
			Issuer:    "consul",
			Audience:  jwt.Audience{"consul"},
			NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Second)),
			Expiry:    jwt.NewNumericDate(now.Add(5 * time.Minute)),
		}, map[string]interface{}{
			"consul_node_name": "test-client",
			"consul_segment":   "alpha",
		})
		require.NoError(t, err)

		pr, pw := io.Pipe()
		defer pw.Close()

		detectedFailure := make(chan struct{})
		go func() {
			scan := bufio.NewScanner(pr)
			found := false
			for scan.Scan() {
				line := scan.Text()
				if !found && strings.Contains(line, `Permission denied: Failed JWT claim assertion`) {
					close(detectedFailure)
					found = true
				}
			}
		}()

		client := &TestAgent{Name: "test-client",
			LogOutput: io.MultiWriter(pw, os.Stderr),
			Overrides: `
			connect {
				test_ca_leaf_root_change_spread = "1ns"
			}
		`,
			HCL: `
			bootstrap = false
			server = false
			ca_file = "` + caFile + `"
			verify_outgoing = true
			verify_server_hostname = true
			node_name = "test-client"
			segment = "beta"
			ports {
				server = ` + strconv.Itoa(srv.Config.RPCBindAddr.Port) + `
			}
			auto_config {
				enabled = true
				intro_token = "` + token + `"
				server_addresses = ["` + srv.Config.RPCBindAddr.String() + `"]
			}`,
		}

		errorCh := make(chan error, 1)
		go func() {
			defer client.Shutdown()
			errorCh <- client.Start(t)
		}()

		select {
		case <-time.After(100 * time.Millisecond):
			t.Fatalf("the bad JWT still appears to have worked or is otherwise failing differently")
		case err := <-errorCh:
			if err == nil {
				t.Fatalf("client start completed successfully with bad JWT")
			} else {
				t.Fatalf("client start completed in error with bad JWT: %v", err)
			}
		case <-detectedFailure:
			// yay, it properly failed
			//
			// example long form error:
			// [ERROR] agent.auto_config: AutoConfig.InitialConfiguration RPC failed: addr=127.0.0.1:29506 error="rpcinsecure error making call: Permission denied: Failed JWT claim assertion"
		}
	})

	testutil.RunStep(t, "good JWT", func(t *testing.T) {
		// sign a JWT token
		now := time.Now()
		token, err := oidcauthtest.SignJWT(priv, jwt.Claims{
			Subject:   "consul",
			Issuer:    "consul",
			Audience:  jwt.Audience{"consul"},
			NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Second)),
			Expiry:    jwt.NewNumericDate(now.Add(5 * time.Minute)),
		}, map[string]interface{}{
			"consul_node_name": "test-client",
			"consul_segment":   "alpha",
		})
		require.NoError(t, err)

		client := StartTestAgent(t, TestAgent{Name: "test-client",
			Overrides: `
			connect {
				test_ca_leaf_root_change_spread = "1ns"
			}
		`,
			HCL: `
			bootstrap = false
			server = false
			ca_file = "` + caFile + `"
			verify_outgoing = true
			verify_server_hostname = true
			node_name = "test-client"
			segment = "alpha"
			ports {
				server = ` + strconv.Itoa(srv.Config.RPCBindAddr.Port) + `
			}
			auto_config {
				enabled = true
				intro_token = "` + token + `"
				server_addresses = ["` + srv.Config.RPCBindAddr.String() + `"]
			}`,
		})

		defer client.Shutdown()

		retry.Run(t, func(r *retry.R) {
			require.NotNil(r, client.Agent.tlsConfigurator.Cert())
		})

		// when this is successful we managed to get the gossip key and serf addresses to bind to
		// and then connect. Additionally we would have to have certificates or else the
		// verify_incoming config on the server would not let it work.
		testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

		// spot check that we now have an ACL token
		require.NotEmpty(t, client.tokens.AgentToken())

		// grab the existing cert
		cert1 := client.Agent.tlsConfigurator.Cert()
		require.NotNil(t, cert1)

		// force a roots rotation by updating the CA config
		t.Logf("Forcing roots rotation on the server")
		ca := connect.TestCA(t, nil)
		req := &structs.CARequest{
			Datacenter:   "dc1",
			WriteRequest: structs.WriteRequest{Token: TestDefaultInitialManagementToken},
			Config: &structs.CAConfiguration{
				Provider: "consul",
				Config: map[string]interface{}{
					"LeafCertTTL":         "1h",
					"PrivateKey":          ca.SigningKey,
					"RootCert":            ca.RootCert,
					"IntermediateCertTTL": "3h",
				},
			},
		}
		var reply interface{}
		require.NoError(t, srv.RPC("ConnectCA.ConfigurationSet", &req, &reply))

		// ensure that a new cert gets generated and pushed into the TLS configurator
		retry.Run(t, func(r *retry.R) {
			require.NotEqual(r, cert1, client.Agent.tlsConfigurator.Cert())

			// check that the on disk certs match expectations
			data, err := ioutil.ReadFile(filepath.Join(client.DataDir, "auto-config.json"))
			require.NoError(r, err)
			rdr := strings.NewReader(string(data))

			var resp pbautoconf.AutoConfigResponse
			pbUnmarshaler := &jsonpb.Unmarshaler{
				AllowUnknownFields: false,
			}
			require.NoError(r, pbUnmarshaler.Unmarshal(rdr, &resp), "data: %s", data)

			actual, err := tls.X509KeyPair([]byte(resp.Certificate.CertPEM), []byte(resp.Certificate.PrivateKeyPEM))
			require.NoError(r, err)
			require.Equal(r, client.Agent.tlsConfigurator.Cert(), &actual)
		})
	})
}

func TestAgent_AutoEncrypt_Partitioned(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	// eventually this test should really live with integration tests
	// the goal here is to have one test server and another test client
	// spin up both agents and allow the server to authorize the auto encrypt
	// request and then see the client get a TLS certificate
	cfgDir := testutil.TempDir(t, "auto-encrypt")

	// write some test TLS certificates out to the cfg dir
	cert, key, cacert, err := testTLSCertificates("server.dc1.consul")
	require.NoError(t, err)

	certFile := filepath.Join(cfgDir, "cert.pem")
	caFile := filepath.Join(cfgDir, "cacert.pem")
	keyFile := filepath.Join(cfgDir, "key.pem")

	require.NoError(t, ioutil.WriteFile(certFile, []byte(cert), 0600))
	require.NoError(t, ioutil.WriteFile(caFile, []byte(cacert), 0600))
	require.NoError(t, ioutil.WriteFile(keyFile, []byte(key), 0600))

	hclConfig := TestACLConfigWithParams(nil) + `
		verify_incoming = true
		verify_outgoing = true
		verify_server_hostname = true
		ca_file = "` + caFile + `"
		cert_file = "` + certFile + `"
		key_file = "` + keyFile + `"
		connect { enabled = true }
		auto_encrypt { allow_tls = true }
	`

	srv := StartTestAgent(t, TestAgent{Name: "test-server", HCL: hclConfig})
	defer srv.Shutdown()

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// create partitions
	for _, name := range []string{"ap1", "ap2"} {
		_, err = upsertTestPartition(srv.rpcClientPartitions, TestDefaultInitialManagementToken, name, nil)
		require.NoError(t, err)
	}

	// need to wait until server spins up the partitioned serf instance
	retry.Run(t, func(r *retry.R) {
		parts, err := srv.ListSerfPartitions()
		require.NoError(r, err)
		require.Len(r, parts, 3)
	})

	client := StartTestAgent(t, TestAgent{Name: "test-client", HCL: TestACLConfigWithParams(nil) + `
	   bootstrap = false
		server = false
		ca_file = "` + caFile + `"
		verify_outgoing = true
		verify_server_hostname = true
		node_name = "test-client"
		partition = "ap1"
		auto_encrypt {
			tls = true
		}
		ports {
			server = ` + strconv.Itoa(srv.Config.RPCBindAddr.Port) + `
		}
		retry_join = ["` + srv.Config.SerfBindAddrLAN.String() + `"]`,
		UseHTTPS: true,
	})

	defer client.Shutdown()

	// when this is successful we managed to get a TLS certificate and are using it for
	// encrypted RPC connections.
	testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultInitialManagementToken))

	// now we need to validate that our certificate has the correct CN
	aeCert := client.tlsConfigurator.Cert()
	require.NotNil(t, aeCert)

	id := connect.SpiffeIDAgent{
		Host:       connect.TestClusterID + ".consul",
		Datacenter: "dc1",
		Agent:      "test-client",
		Partition:  "ap1",
	}
	x509Cert, err := x509.ParseCertificate(aeCert.Certificate[0])
	require.NoError(t, err)
	require.Empty(t, x509Cert.Subject.CommonName)
	require.Len(t, x509Cert.URIs, 1)
	require.Equal(t, id.URI(), x509Cert.URIs[0])
}
