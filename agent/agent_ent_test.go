// +build consulent

package agent

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/stretchr/testify/require"
	"gotest.tools/v3/env"
)

// The MSP tokens should be loaded from config into the internal token store
func TestAgent_loadTokens_Ent(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()
	a := NewTestAgent(t, `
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
	if licensemanager.BuiltinLicense {
		// TODO (licensing) - next PR should probably remove this
		t.Skip("test not applicable for builds with builtin licensing")
	}

	// create the test server
	srv := NewTestAgent(t, TestACLConfigWithParams(nil))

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
	client := NewTestAgent(t, clientConfig)
	require.NotNil(t, client)
	testrpc.WaitForTestAgent(t, client.RPC, "dc1", testrpc.WithToken(TestDefaultMasterToken))

	srvLic, err := srv.baseDeps.LicenseManager.License()
	require.NoError(t, err)
	clientLic, err := client.baseDeps.LicenseManager.License()
	require.NoError(t, err)
	require.Equal(t, srvLic, clientLic)

}

// clearEnvLicense is used to unset all the environment variables
// containing the license. If you use this helper then your test
// CANNOT be parallelized as it will impact other test agents.
func clearEnvLicense(t *testing.T) {
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", "")
}
