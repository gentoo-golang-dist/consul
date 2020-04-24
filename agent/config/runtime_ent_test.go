// +build consulent

package config

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil"
)

var enterpriseConfigKeyWarnings []string
var enterpriseNonVotingServerWarnings []string
var entMetaJSON = `{"Namespace": ""}`

var entRuntimeConfigSanitize = `{
	"ACLMSPDisableBootstrap": false,
	"ACLServiceProviderTokens": [],
	"DNSPreferNamespace": false,
	"AuditEnabled": false,
	"AuditSinks": []
}`

var entFullRuntimeConfig = EnterpriseRuntimeConfig{
	ACLMSPDisableBootstrap: true,
	DNSPreferNamespace:     true,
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
	AuditEnabled: true,
	AuditSinks: []event.AuditSink{
		{
			Name:              "test",
			Type:              "file",
			Format:            "json",
			Path:              "/test/path",
			DeliveryGuarantee: "best-effort",
			RotateBytes:       0,
			RotateDuration:    0,
			RotateMaxFiles:    0,
		},
	},
}

// Enterprise equivalent of TestConfigFlagsAndEdgecases
// used for flags validated in ent-only code
func TestEntConfigFlagsAndEdgecases(t *testing.T) {
	dataDir := testutil.TempDir(t, "consul")
	defer os.RemoveAll(dataDir)

	tests := []configTest{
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
			err: "acl.tokens.managed_service_provider contains an invalid UUID: \"\"",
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
			err: "acl.tokens.managed_service_provider contains an invalid UUID",
		},
	}

	testConfig(t, tests, dataDir)
}
