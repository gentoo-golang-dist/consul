//go:build consulent
// +build consulent

package snapshot

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/consul/logging"
	"github.com/stretchr/testify/require"
)

func TestConfig(t *testing.T) {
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
    "local_storage": {
      "path": "my-path"
    },
    "aws_storage": {
      "access_key_id": "my-access-key",
      "secret_access_key": "my-secret-key",
      "s3_region": "my-region",
      "s3_endpoint": "my-endpoint",
      "s3_bucket": "my-bucket",
      "s3_key_prefix": "my-key-prefix"
    },
    "azure_blob_storage": {
      "account_name": "my-account-name",
      "account_key": "my-account-key",
      "container_name": "my-container-name",
      "environment": "AZUREPUBLICCLOUD"
    },
    "license_path": "/path/to/license.hclic"
  }
}`)
	ok, human, err := DecodeConfig(buf)
	if !ok || err != nil {
		t.Fatalf("ok: %v err: %v", ok, err)
	}

	config := DefaultConfig()
	MergeConfig(config, human)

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
			Path: "my-path",
		},
		S3: S3LibrarianConfig{
			AccessKeyID:     "my-access-key",
			SecretAccessKey: "my-secret-key",
			Region:          "my-region",
			Endpoint:        "my-endpoint",
			Bucket:          "my-bucket",
			KeyPrefix:       "my-key-prefix",
		},
		AzureBlob: AzureBlobLibrarianConfig{
			AccountName:   "my-account-name",
			AccountKey:    "my-account-key",
			ContainerName: "my-container-name",
			Environment:   "AZUREPUBLICCLOUD",
		},
	}
	require.Equal(t, config, expected, "The config parsed do not match the config file")

	paths := []string{
		"../test/snapshot_agent/merge",
	}
	if err := MergeConfigPaths(config, paths); err != nil {
		t.Fatalf("err: %v", err)
	}

	expected.Agent.Interval = 2 * time.Hour // from b.json
	if !reflect.DeepEqual(config, expected) {
		t.Fatalf("bad: %#v", *config)
	}

	paths = append(paths, "../test/snapshot_agent/merge/subdir/c.json")
	if err := MergeConfigPaths(config, paths); err != nil {
		t.Fatalf("err: %v", err)
	}

	expected.Agent.Interval = 5 * time.Hour // from c.json
	if !reflect.DeepEqual(config, expected) {
		t.Fatalf("bad: %#v", *config)
	}
}

func TestConfig_MergeNotFound(t *testing.T) {
	paths := []string{
		"../test/snapshot_agent/merge/empty",
	}

	config := DefaultConfig()
	err := MergeConfigPaths(config, paths)
	if err == nil || !strings.Contains(err.Error(), "no snapshot_agent objects found") {
		t.Fatalf("err: %v", err)
	}
}
