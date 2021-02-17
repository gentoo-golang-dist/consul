// +build consulent

package config

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/sdk/testutil"
)

var enterpriseConfigKeyWarnings []string
var enterpriseReadReplicaWarnings []string

var testRuntimeConfigSanitizeExpectedFilename = "TestRuntimeConfig_Sanitize-enterprise.golden"

func entFullRuntimeConfig(rt *RuntimeConfig) {
	rt.EnterpriseRuntimeConfig = EnterpriseRuntimeConfig{
		ACLMSPDisableBootstrap: true,
		DNSPreferNamespace:     true,
		AuditEnabled:           false,
		AuditSinks:             nil,
	}
	rt.ACLTokens.EnterpriseConfig = token.EnterpriseConfig{
		ACLServiceProviderTokens: []structs.ServiceProviderToken{
			{
				AccessorID: "first",
				SecretID:   "fb0cee1f-2847-467c-99db-a897cff5fd4d",
			},
			{
				AccessorID: "second",
				SecretID:   "1046c8da-e166-4667-897a-aefb343db9db",
			},
		},
	}
}

// Enterprise equivalent of TestConfigFlagsAndEdgecases
// used for flags validated in ent-only code
func TestLoad_IntegrationWithFlags_Enterprise(t *testing.T) {
	dataDir := testutil.TempDir(t, "consul")
	defer os.RemoveAll(dataDir)

	tests := []testCase{
		{
			desc: "managed_service_provider cannot contain empty string",
			args: []string{`-data-dir=` + dataDir},
			json: []string{`{ 
			"acl": {
				"tokens": { 
					"managed_service_provider": [
						{"secret_id": ""}
					]
				} 
			} }`},
			hcl: []string{`
			acl = { 
				tokens = { 
					managed_service_provider = [
						{secret_id = ""}
					]
				} 
			}`},
			expectedErr: "acl.tokens.managed_service_provider contains an invalid UUID: \"\"",
		},
		{
			desc: "All tokens in managed_service_provider must be UUIDs",
			args: []string{`-data-dir=` + dataDir},
			json: []string{`{ 
			"acl": {
				"tokens": { 
					"managed_service_provider": [
						{"secret_id": "1802e62f-f3f4-4fd8-8819-fc659509304c"},
						{"secret_id": "a"}
					]
				} 
			} }`},
			hcl: []string{`
			acl = { 
				tokens = { 
					managed_service_provider = [
						{secret_id = "1802e62f-f3f4-4fd8-8819-fc659509304c"}, 
						{secret_id = "a"}
					]
				} 
			}`},
			expectedErr: "acl.tokens.managed_service_provider contains an invalid UUID",
		},
	}

	for _, tc := range tests {
		for _, format := range []string{"json", "hcl"} {
			name := fmt.Sprintf("%v_%v", tc.desc, format)
			t.Run(name, tc.run(format, dataDir))
		}
	}
}
