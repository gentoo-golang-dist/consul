//go:build consulent
// +build consulent

package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashicorp/go-licensing/v2"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"
	"gotest.tools/v3/env"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/ipaddr"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/sdk/freeport"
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

func genLicense(t *testing.T, duration time.Duration, flags map[string]interface{}) string {
	t.Helper()
	now := time.Now()

	lic := &licensing.License{
		LicenseID:      "testing",
		CustomerID:     "testing",
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(duration),
		Product:        "consul",
		InstallationID: "*",
		Flags:          flags,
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
					master = "0551863d-0918-4f36-943f-beede979f876"
					agent = "0551863d-0918-4f36-943f-beede979f876"
				}
			}
		`}
		err := a.Start(t)
		require.Error(t, err)
		require.Contains(t, err.Error(), "client agents require start_join or retry_join configuration to be able to automatically retrieve the license from the servers")
	})
}

func TestAgent_LicenseRetrieval(t *testing.T) {
	// create the test server
	srv := licenseAgent(t, TestACLConfigWithParams(nil))

	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	a := licenseAgent(t, fmt.Sprintf(`
	server = false
	bootstrap = false
	retry_join = ["127.0.0.1:%d"]
	ports {
		server = %d
	}
	%s
	`, srv.Config.SerfPortLAN, srv.Config.ServerPort, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	// now that the server should have the real license we move it to a temp dir
	original, licensePath := moveLicenseToTempDir(t)

	// overwrite the on disk license with a custom one
	signed := genLicense(t, time.Hour, allModules)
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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	signed := genLicense(t, time.Hour, allModules)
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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	signed := genLicense(t, time.Hour, allModules)

	a := licenseAgent(t, fmt.Sprintf(`
	license_path = "%s"
	%s
	`, licensePath, TestACLConfigWithParams(nil)))

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	original, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, allModules)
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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	signed1 := genLicense(t, time.Hour, allModules)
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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	_, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, allModules)
	// put the first generated license on disk, we don't want to use the real
	// license so that we can distinguish between the servers license and
	// the clients config based license (basically ensure auto-retrieval isn't
	// happening)
	require.NoError(t, ioutil.WriteFile(licensePath, []byte(signed1), 0600))

	signed2 := genLicense(t, time.Hour, allModules)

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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	original, licensePath := moveLicenseToTempDir(t)

	signed1 := genLicense(t, time.Hour, allModules)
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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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
	testrpc.WaitForTestAgent(t, srv.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	// ensure the server is using the right license
	signed, _ := srv.baseDeps.LicenseManager.SignedLicense()
	require.Equal(t, original, signed)

	// generate an update for the license
	updateSigned := genLicense(t, time.Hour, allModules)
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

	testrpc.WaitForTestAgent(t, a.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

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

	segPorts := freeport.MustTake(1)
	defer freeport.Return(segPorts)

	// 1 server, 2 partitioned clients, and 2 segment clients
	s1 := StartTestAgent(t, TestAgent{Name: "server", HCL: fmt.Sprintf(`
		node_name = "server"
		bootstrap = true
		bootstrap_expect = 1
		server = true
		serf_lan_allowed_cidrs = ["127.0.0.1/32"]
		segments = [{ name = "alpha" port = %d }]
	`, segPorts[0])})
	defer s1.Shutdown()
	testrpc.WaitForTestAgent(t, s1.RPC, "dc1")

	var (
		serverAddrLAN          = fmt.Sprintf("127.0.0.1:%d", s1.Config.SerfPortLAN)
		serverAddrAlphaSegment = fmt.Sprintf("127.0.0.1:%d", segPorts[0])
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
	_, err = foo2.JoinLAN([]string{serverAddrLAN}, &structs.EnterpriseMeta{Partition: "foo"})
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
		return structs.PartitionOrDefault(member.Tags["ap"])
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
		_, err := foo1.JoinLAN([]string{serverAddrLAN}, &structs.EnterpriseMeta{Partition: "foo"})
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
	ports := freeport.MustTake(1)
	defer freeport.Return(ports)

	addr := ipaddr.FormatAddressPort(ip, ports[0])
	l, err := net.Listen("tcp", addr)
	l.Close()
	if err != nil {
		t.Skipf("Cannot bind on %s, to run on Mac OS: `sudo ifconfig lo0 alias %s up`", ip, ip)
	}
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
		}, &structs.EnterpriseMeta{Partition: "foo"})
		require.NoError(t, err)

		testrpc.WaitForLeader(t, a.RPC, "dc1")
		testrpc.WaitForTestAgent(t, a.RPC, "dc1")

		entMeta := &structs.EnterpriseMeta{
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
		}, &structs.EnterpriseMeta{Partition: "bar"})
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
