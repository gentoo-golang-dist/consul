// +build consulent

package agent

import (
	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
	"testing"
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
