//go:build consulent

package snapshot

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/logging"
)

func TestConfig_MergeConfigPaths(t *testing.T) {
	buf := bytes.NewBufferString(`
{
	"snapshot_agent": {
		"http_addr": "1.2.3.4:8500",
		"token": "my-token",
		"datacenter": "my-datacenter",
		"ca_file": "ca.pem",
		"ca_path": "ca/",
		"cert_file": "cert.pem",
		"key_file": "key.pem",
		"tls_server_name": "server.consul",
		"login": {
			"auth_method": "test-method",
			"bearer_token": "token",
			"meta": {
			   "key": "value"
			}
		},
		"log": {
			"level": "my-log-level",
			"log_json": true,
			"enable_syslog": true,
			"syslog_facility": "my-syslog-facility"
		},
		"snapshot": {
		  "interval": "23h",
		  "retain": 5,
		  "stale": true,
		  "service": "my-service",
		  "deregister_after": "23m",
		  "lock_key": "my-lock-key",
		  "max_failures": 11,
		  "local_scratch_path": "/snapshot/tmp/dir"
		},
		"license_path": "/path/to/license.hclic",
		"local_storage": {
			"path": "my-path"
		}
	}
}`)
	snapshotAgentFound, human, err := DecodeConfig(buf)
	require.NoError(t, err)
	require.True(t, snapshotAgentFound)

	config := DefaultConfig()
	MergeConfig(config, human, UpdatedByFile)

	expected := &Config{
		HTTPAddr:      "1.2.3.4:8500",
		Datacenter:    "my-datacenter",
		CAFile:        "ca.pem",
		CAPath:        "ca/",
		CertFile:      "cert.pem",
		KeyFile:       "key.pem",
		TLSServerName: "server.consul",
		Logger: logging.Config{
			LogLevel:       "my-log-level",
			LogJSON:        true,
			EnableSyslog:   true,
			SyslogFacility: "my-syslog-facility",
		},
		Agent: AgentConfig{
			Token:            "my-token",
			Interval:         23 * time.Hour,
			Retain:           5,
			AllowStale:       true,
			Service:          "my-service",
			DeregisterAfter:  23 * time.Minute,
			LockKey:          "my-lock-key",
			MaxFailures:      11,
			LocalScratchPath: "/snapshot/tmp/dir",
			LicensePath:      "/path/to/license.hclic",
			Login: LoginConfig{
				AuthMethod:  "test-method",
				BearerToken: "token",
				Meta: map[string]string{
					"key": "value",
				},
			},
			BuildDate: time.Date(1970, time.January, 1, 0, 0, 1, 0, time.UTC),
		},
		Local: LocalLibrarianConfig{
			Path:          "my-path",
			LastUpdatedBy: UpdatedByFile,
		},
		S3: S3LibrarianConfig{
			LastUpdatedBy: UpdatedByFile,
		},
		AzureBlob: AzureBlobLibrarianConfig{
			LastUpdatedBy: UpdatedByFile,
		},
		GCS: GCSLibrarianConfig{
			LastUpdatedBy: UpdatedByFile,
		},
	}
	require.Equal(t, expected, config)

	// Merge in directory (non-recursive)
	paths := []string{"../test/snapshot_agent/merge"}
	require.NoError(t, MergeConfigPaths(config, paths))
	expected.Agent.Interval = 2 * time.Hour // from b.json (overwrites a.json)
	require.Equal(t, expected, config)

	// Merge in a single file
	paths = append(paths, "../test/snapshot_agent/merge/subdir/c.json")
	require.NoError(t, MergeConfigPaths(config, paths))
	expected.Agent.Interval = 5 * time.Hour // from c.json
	require.Equal(t, expected, config)
}

func TestConfig_Destinations(t *testing.T) {
	type testCase struct {
		snippet  string
		actual   func(config *Config) any // actual xLibrarianConfig
		expected any                      // expected xLibrarianConfig
	}

	testCases := map[string]testCase{
		"deprecated top level single local_storage": {
			snippet: `
				"local_storage": {
					"path": "my-path"
				}`,
			actual: func(config *Config) any { return config.Local },
			expected: LocalLibrarianConfig{
				Path:          "my-path",
				LastUpdatedBy: UpdatedByFile,
			},
		},
		"deprecated top level single aws_storage": {
			snippet: `
				"aws_storage": {
					"access_key_id": "my-access-key",
					"secret_access_key": "my-secret-key",
					"s3_region": "my-region",
					"s3_endpoint": "my-endpoint",
					"s3_bucket": "my-bucket",
					"s3_key_prefix": "my-key-prefix"
				}`,
			actual: func(config *Config) any { return config.S3 },
			expected: S3LibrarianConfig{
				AccessKeyID:     "my-access-key",
				SecretAccessKey: "my-secret-key",
				Region:          "my-region",
				Endpoint:        "my-endpoint",
				Bucket:          "my-bucket",
				KeyPrefix:       "my-key-prefix",
				LastUpdatedBy:   UpdatedByFile,
			},
		},
		"deprecated top level single azure_blob_storage": {
			snippet: `
				"azure_blob_storage": {
					"account_name": "my-account-name",
					"account_key": "my-account-key",
					"container_name": "my-container-name",
					"environment": "AZUREPUBLICCLOUD"
				}`,
			actual: func(config *Config) any { return config.AzureBlob },
			expected: AzureBlobLibrarianConfig{
				AccountName:   "my-account-name",
				AccountKey:    "my-account-key",
				ContainerName: "my-container-name",
				Environment:   "AZUREPUBLICCLOUD",
				LastUpdatedBy: UpdatedByFile,
			},
		},
		"deprecated top level single google_storage": {
			snippet: `
				"google_storage": {
					"bucket": "my-bucket"
				}`,
			actual: func(config *Config) any { return config.GCS },
			expected: GCSLibrarianConfig{
				Bucket:        "my-bucket",
				LastUpdatedBy: UpdatedByFile,
			},
		},
		"multiple backup_destinations": {
			snippet: `
			"backup_destinations" : {
				"local_storage": [
					{
						"path": "my-path1"
					},
					{
						"path": "my-path2"
					}
			    ],
				"aws_storage": [
					{
						"access_key_id": "access-key-3",
						"secret_access_key": "secret-key-3",
						"s3_region": "region-3",
						"s3_endpoint": "endpoint-3",
						"s3_bucket": "bucket-3",
						"s3_key_prefix": "key-prefix-3"
					},
					{
						"access_key_id": "access-key-4",
						"secret_access_key": "secret-key-4",
						"s3_region": "region-4",
						"s3_endpoint": "endpoint-4",
						"s3_bucket": "bucket-4",
						"s3_key_prefix": "key-prefix-4"
					}            
				],
				"azure_blob_storage": [
					{
						"account_name": "account-name-5",
						"account_key": "account-key-5",
						"container_name": "container-name-5",
						"environment": "AZUREPUBLICCLOUD-5"
					},
					{
						"account_name": "account-name-6",
						"account_key": "account-key-6",
						"container_name": "container-name-6",
						"environment": "AZUREPUBLICCLOUD-6"
					}            
				],
				"google_storage":[
					{
						"bucket": "bucket-7"
					},
					{
						"bucket": "bucket-8"
					}
				]
			}`,
			actual: func(config *Config) any { return config.BackupDestinations },
			expected: BackupDestinations{
				LocalConfigs: []LocalLibrarianConfig{
					{
						Path:          "my-path1",
						LastUpdatedBy: UpdatedByFile,
					},
					{
						Path:          "my-path2",
						LastUpdatedBy: UpdatedByFile,
					},
				},
				S3Configs: []S3LibrarianConfig{
					{
						AccessKeyID:     "access-key-3",
						SecretAccessKey: "secret-key-3",
						Region:          "region-3",
						Endpoint:        "endpoint-3",
						Bucket:          "bucket-3",
						KeyPrefix:       "key-prefix-3",
						LastUpdatedBy:   UpdatedByFile,
					},
					{
						AccessKeyID:     "access-key-4",
						SecretAccessKey: "secret-key-4",
						Region:          "region-4",
						Endpoint:        "endpoint-4",
						Bucket:          "bucket-4",
						KeyPrefix:       "key-prefix-4",
						LastUpdatedBy:   UpdatedByFile,
					},
				},
				AzureBlobConfigs: []AzureBlobLibrarianConfig{
					{
						AccountName:   "account-name-5",
						AccountKey:    "account-key-5",
						ContainerName: "container-name-5",
						Environment:   "AZUREPUBLICCLOUD-5",
						LastUpdatedBy: UpdatedByFile,
					},
					{
						AccountName:   "account-name-6",
						AccountKey:    "account-key-6",
						ContainerName: "container-name-6",
						Environment:   "AZUREPUBLICCLOUD-6",
						LastUpdatedBy: UpdatedByFile,
					},
				},
				GCSConfigs: []GCSLibrarianConfig{
					{
						Bucket:        "bucket-7",
						LastUpdatedBy: UpdatedByFile,
					},
					{
						Bucket:        "bucket-8",
						LastUpdatedBy: UpdatedByFile,
					},
				},
			},
		},
	}
	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			buf := bytes.NewBufferString(fmt.Sprintf(`{
				"snapshot_agent": {
					%s
				}
			}`, tc.snippet))
			snapshotAgentFound, human, err := DecodeConfig(buf)
			require.NoError(t, err)
			require.True(t, snapshotAgentFound)

			config := DefaultConfig()

			MergeConfig(config, human, UpdatedByFile)
			require.Equal(t, tc.expected, tc.actual(config))
		})
	}
}

func TestConfig_MergeNotFound(t *testing.T) {
	config := DefaultConfig()
	err := MergeConfigPaths(config, []string{"../test/snapshot_agent/merge/empty"})
	require.ErrorContains(t, err, "no snapshot_agent objects found")
}
