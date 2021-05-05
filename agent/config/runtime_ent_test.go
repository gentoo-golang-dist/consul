// +build consulent

package config

import (
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

var enterpriseConfigKeyWarnings []string
var enterpriseReadReplicaWarnings []string

var testRuntimeConfigSanitizeExpectedFilename = "TestRuntimeConfig_Sanitize-enterprise.golden"

func entFullRuntimeConfig(rt *RuntimeConfig) {
	rt.EnterpriseRuntimeConfig = EnterpriseRuntimeConfig{
		ACLMSPDisableBootstrap: true,
		DNSPreferNamespace:     true,
		AuditEnabled:           true,
		AuditSinks:             nil,
		LicensePath:            "/path/to/license.lic",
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
			FlagValues: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			},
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
			FlagValues: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			},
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
            sink "sinkname" {
              name   = "ignored"
              type   = "file"
              format = "json"
              path   = "data/audit/audit.json"
              delivery_guarantee = "best-effort"
            }
        }`

		opts := LoadOpts{
			FlagValues: Config{
				DataDir: &dir,
				ACL:     ACL{Enabled: ptrBool(true)},
			},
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

func TestEnterpriseRuntimeConfig_License(t *testing.T) {
	d := t.TempDir()
	lic1 := filepath.Join(d, "one.lic")
	lic2 := filepath.Join(d, "two.lic")

	require.NoError(t, ioutil.WriteFile(lic1, []byte("one"), 0600))
	require.NoError(t, ioutil.WriteFile(lic2, []byte("two"), 0600))

	type testCase struct {
		blobVar    string
		pathVar    string
		pathConfig string
		err        string
		expected   string
	}

	cases := map[string]testCase{
		"env-var-precedence": {
			blobVar:    "env",
			pathVar:    "/not/found",
			pathConfig: "/not/found",
			expected:   "env",
		},
		"env-path-precedence": {
			pathVar:    lic1,
			pathConfig: "/not/found",
			expected:   "one",
		},
		"use-config": {
			pathConfig: lic2,
			expected:   "two",
		},
		"read-error": {
			pathConfig: "/not/found",
			err:        "error reading from license file \"/not/found\": open /not/found: no such file or directory",
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			rt := EnterpriseRuntimeConfig{
				LicensePath: tcase.pathConfig,
			}

			os.Setenv(licenseEnvVar, tcase.blobVar)
			os.Setenv(licensePathEnvVar, tcase.pathVar)

			l, err := rt.License()
			if tcase.err != "" {
				require.Error(t, err)
				require.Empty(t, l)
				require.Contains(t, err.Error(), tcase.err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tcase.expected, l)
			}
		})
	}
}
