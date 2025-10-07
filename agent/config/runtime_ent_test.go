//go:build consulent

package config

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/consul/reporting"
	"github.com/hashicorp/consul/agent/event"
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
		AuditEnabled:           true,
		AuditRPCEnabled:        false,
		AuditSinks:             nil,
		LicensePath:            "/path/to/license.lic",
		LicensePollBaseTime:    6 * time.Hour,
		LicensePollMaxTime:     24 * time.Hour,
		LicenseUpdateBaseTime:  time.Minute,
		LicenseUpdateMaxTime:   20 * time.Minute,
		// Note: we can't test the normal round trip of the Partition field
		// because the default FullConfig test is for a server, and the
		// partition field is not valid to set for a server.
		Partition: "",
	}
	rt.Reporting.SnapshotRetentionTime = reporting.DefaultSnapshotRetention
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
		{
			desc: "partition config on a client",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=false`,
			},
			json: []string{`{ "partition": "foo" }`},
			hcl:  []string{`partition = "foo"`},
			expected: func(rt *RuntimeConfig) {
				rt.DataDir = dataDir
				rt.Partition = "foo"
				// server things
				rt.ServerMode = false
				// rt.LeaveOnTerm = false
				// rt.SkipLeaveOnInt = true
				// rt.RPCConfig.EnableStreaming = true
				rt.AutoConfig.Authorizer.AuthMethod.Partition = "foo"
			},
		},
		{
			desc: "partition config on a server",
			args: []string{
				`-data-dir=` + dataDir,
				`-server`,
			},
			json:        []string{`{ "partition": "foo" }`},
			hcl:         []string{`partition = "foo"`},
			expectedErr: `cannot set 'partition' config on a server`,
		},
		{
			desc: "segment name and partition name are mutually exclusive on agents",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=false`,
			},
			json:        []string{`{ "server": false, "segment": "a", "partition": "b"}`},
			hcl:         []string{` server = false segment = "a" partition = "b"`},
			expectedErr: `cannot set 'partition' and 'segment' at the same time`,
		},
	}

	for _, tc := range tests {
		for _, format := range []string{"json", "hcl"} {
			name := fmt.Sprintf("%v_%v", tc.desc, format)
			t.Run(name, tc.run(format, dataDir))
		}
	}
}

func TestLoad_AuditLoggingConfig(t *testing.T) {
	dir := testutil.TempDir(t, t.Name())

	expected := []event.AuditSink{
		{
			Name:              "sinkname",
			Type:              "file",
			Format:            "json",
			Path:              "data/audit/audit.json",
			DeliveryGuarantee: "best-effort",
			RotateDuration:    24 * time.Hour,
			RotateMaxFiles:    15,
			RotateBytes:       25165824,
		},
	}

	t.Run("load from JSON", func(t *testing.T) {
		content := `{
			"audit": {
				"enabled": true,
				"rpc_enabled": true,
				"sink": {
					"sinkname": {
						"type": "file",
						"format": "json",
						"path": "data/audit/audit.json",
						"delivery_guarantee": "best-effort",
						"rotate_duration": "24h",
						"rotate_max_files": 15,
						"rotate_bytes": 25165824
					}
				}
			}
		}`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			}},
			Overrides: []Source{
				FileSource{
					Name:   "sinks.json",
					Format: "json",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, expected, result.RuntimeConfig.AuditSinks)
	})

	t.Run("load from HCL", func(t *testing.T) {
		content := `
		  audit {
			enabled = true
			rpc_enabled = true
			sink "sinkname" {
			  type   = "file"
			  format = "json"
			  path   = "data/audit/audit.json"
			  delivery_guarantee = "best-effort"
			  rotate_duration = "24h"
			  rotate_max_files = 15
			  rotate_bytes = 25165824
			}
		}`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			}},
			Overrides: []Source{
				FileSource{
					Name:   "sinks.hcl",
					Format: "hcl",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, expected, result.RuntimeConfig.AuditSinks)
	})

	t.Run("with deprecated Name field", func(t *testing.T) {
		content := `
          audit {
            enabled = true
            rpc_enabled = false
            sink "sinkname" {
              name   = "ignored"
              type   = "file"
              format = "json"
              path   = "data/audit/audit.json"
              delivery_guarantee = "best-effort"
            }
        }`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			}},
			Overrides: []Source{
				FileSource{
					Name:   "sinks.hcl",
					Format: "hcl",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 1)
		require.Contains(t, result.Warnings[0], "audit.sink[].name is deprecated")
	})
}

func TestLoad_ReportingConfig(t *testing.T) {
	dir := testutil.TempDir(t, t.Name())

	t.Run("load from JSON", func(t *testing.T) {
		content := `{
			"reporting": {
				"license": {
					"enabled": false
				}
			}
		}`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
			}},
			Overrides: []Source{
				FileSource{
					Name:   "reporting.json",
					Format: "json",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, false, result.RuntimeConfig.Reporting.License.Enabled)
		require.Equal(t, reporting.DefaultSnapshotRetention, result.RuntimeConfig.Reporting.SnapshotRetentionTime)
	})

	t.Run("load from HCL", func(t *testing.T) {
		content := `
		  reporting {
		    license {
			  enabled = false
			}
		}`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
			}},
			Overrides: []Source{
				FileSource{
					Name:   "reporting.hcl",
					Format: "hcl",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, false, result.RuntimeConfig.Reporting.License.Enabled)
		require.Equal(t, reporting.DefaultSnapshotRetention, result.RuntimeConfig.Reporting.SnapshotRetentionTime)
	})

	t.Run("with no value set true is default", func(t *testing.T) {
		content := `{
		}`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
			}},
			Overrides: []Source{
				FileSource{
					Name:   "reporting.hcl",
					Format: "hcl",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, reporting.DefaultSnapshotRetention, result.RuntimeConfig.Reporting.SnapshotRetentionTime)
	})

	t.Run("snapshot retention override", func(t *testing.T) {
		content := `
		  reporting {
		    snapshot_retention_time = "240h"
		  }
		`

		opts := LoadOpts{
			FlagValues: FlagValuesTarget{Config: Config{
				DataDir: &dir,
			}},
			Overrides: []Source{
				FileSource{
					Name:   "reporting_retention.hcl",
					Format: "hcl",
					Data:   content,
				},
			},
		}
		patchLoadOptsShims(&opts)
		result, err := Load(opts)
		require.NoError(t, err)
		require.Len(t, result.Warnings, 0)
		require.Equal(t, 240*time.Hour, result.RuntimeConfig.Reporting.SnapshotRetentionTime)
	})
}
