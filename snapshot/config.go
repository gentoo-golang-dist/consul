//go:build consulent
// +build consulent

package snapshot

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/consul/version"

	"github.com/hashicorp/go-hclog"
	"github.com/mitchellh/mapstructure"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/logging"
)

// Config specifies the complete configuration for a snapshot agent.
type Config struct {
	HTTPAddr      string
	Datacenter    string
	CAFile        string
	CAPath        string
	CertFile      string
	KeyFile       string
	TLSServerName string
	Logger        logging.Config
	Agent         AgentConfig
	Local         LocalLibrarianConfig
	S3            S3LibrarianConfig
	AzureBlob     AzureBlobLibrarianConfig
	GCS           GCSLibrarianConfig
}

func (c *Config) ClientConfig(logger hclog.Logger) *api.Config {
	conf := api.DefaultConfigWithLogger(logger)

	if c.HTTPAddr != "" {
		conf.Address = c.HTTPAddr
	}
	if c.Agent.Token != "" {
		conf.Token = c.Agent.Token
	}
	if c.Datacenter != "" {
		conf.Datacenter = c.Datacenter
	}
	if c.CAFile != "" {
		conf.TLSConfig.CAFile = c.CAFile
	}
	if c.CAPath != "" {
		conf.TLSConfig.CAPath = c.CAPath
	}
	if c.CertFile != "" {
		conf.TLSConfig.CertFile = c.CertFile
	}
	if c.KeyFile != "" {
		conf.TLSConfig.KeyFile = c.KeyFile
	}
	if c.TLSServerName != "" {
		conf.TLSConfig.Address = c.TLSServerName
	}

	return conf
}

// HumanConfig is the config file representation of the snapshot agent config.
// This is a little tedious to keep in sync, but we compose the agent from
// several pieces, so this means we don't need to export the details of this
// format back onto those different pieces (such as mapstructure annotations).
// It also lets us keep the configurations for those pieces more friendly to use
// by having this be pointer-based for merging, but not having to deal with the
// pointers outside of this set of functions.
type HumanConfig struct {
	HTTPAddr      flags.StringValue `mapstructure:"http_addr"`
	Token         flags.StringValue `mapstructure:"token"`
	Datacenter    flags.StringValue `mapstructure:"datacenter"`
	CAFile        flags.StringValue `mapstructure:"ca_file"`
	CAPath        flags.StringValue `mapstructure:"ca_path"`
	CertFile      flags.StringValue `mapstructure:"cert_file"`
	KeyFile       flags.StringValue `mapstructure:"key_file"`
	TLSServerName flags.StringValue `mapstructure:"tls_server_name"`
	Login         struct {
		AuthMethod      flags.StringValue  `mapstructure:"auth_method"`
		BearerToken     flags.StringValue  `mapstructure:"bearer_token"`
		BearerTokenFile flags.StringValue  `mapstructure:"bearer_token_file"`
		Meta            flags.FlagMapValue `mapstructure:"meta"`
	}
	Log struct {
		Level          flags.StringValue `mapstructure:"level"`
		LogJSON        flags.BoolValue   `mapstructure:"log_json"`
		EnableSyslog   flags.BoolValue   `mapstructure:"enable_syslog"`
		SyslogFacility flags.StringValue `mapstructure:"syslog_facility"`
	} `mapstructure:"log"`
	Snapshot struct {
		Interval         flags.DurationValue `mapstructure:"interval"`
		Retain           flags.UintValue     `mapstructure:"retain"`
		AllowStale       flags.BoolValue     `mapstructure:"stale"`
		Service          flags.StringValue   `mapstructure:"service"`
		DeregisterAfter  flags.DurationValue `mapstructure:"deregister_after"`
		LockKey          flags.StringValue   `mapstructure:"lock_key"`
		MaxFailures      flags.UintValue     `mapstructure:"max_failures"`
		LocalScratchPath flags.StringValue   `mapstructure:"local_scratch_path"` // TODO(oss): add website docs for this knob
	} `mapstructure:"snapshot"`
	Local struct {
		Path flags.StringValue `mapstructure:"path"`
	} `mapstructure:"local_storage"`
	S3 struct {
		AccessKeyID          flags.StringValue `mapstructure:"access_key_id"`
		SecretAccessKey      flags.StringValue `mapstructure:"secret_access_key"`
		SessionToken         flags.StringValue `mapstructure:"session_token"`
		IAMEndpoint          flags.StringValue `mapstructure:"iam_endpoint"`
		RoleARN              flags.StringValue `mapstructure:"role_arn"`
		RoleSessionName      flags.StringValue `mapstructure:"role_session_name"`
		WebIdentityTokenFile flags.StringValue `mapstructure:"web_identity_token_file"`
		STSEndpoint          flags.StringValue `mapstructure:"sts_endpoint"`
		Region               flags.StringValue `mapstructure:"s3_region"`
		Endpoint             flags.StringValue `mapstructure:"s3_endpoint"`
		Bucket               flags.StringValue `mapstructure:"s3_bucket"`
		KeyPrefix            flags.StringValue `mapstructure:"s3_key_prefix"`
		ServerSideEncryption flags.BoolValue   `mapstructure:"s3_server_side_encryption"`
		StaticSnapshotName   flags.StringValue `mapstructure:"s3_static_snapshot_name"`
		ForcePathStyle       flags.BoolValue   `mapstructure:"s3_force_path_style"`
		EnableKMS            flags.BoolValue   `mapstructure:"s3_enable_kms"`
		KMSKey               flags.StringValue `mapstructure:"s3_kms_key"`
	} `mapstructure:"aws_storage"`
	AzureBlob struct {
		AccountName   flags.StringValue `mapstructure:"account_name"`
		AccountKey    flags.StringValue `mapstructure:"account_key"`
		ContainerName flags.StringValue `mapstructure:"container_name"`
		Environment   flags.StringValue `mapstructure:"environment"`
	} `mapstructure:"azure_blob_storage"`
	GCS struct {
		Bucket flags.StringValue `mapstructure:"bucket"`
	} `mapstructure:"google_storage"`
	LicensePath flags.StringValue `mapstructure:"license_path"`
}

// DefaultConfig returns a default configuration for the snapshot agent.
func DefaultConfig() *Config {
	defaultHTTPAddr := os.Getenv(api.HTTPAddrEnvName)
	if defaultHTTPAddr == "" {
		defaultHTTPAddr = "127.0.0.1:8500"
	}

	buildDate, _ := time.Parse(time.RFC3339, version.BuildDate)

	return &Config{
		HTTPAddr: defaultHTTPAddr,
		Logger: logging.Config{
			LogLevel:       "INFO",
			SyslogFacility: "LOCAL0",
		},
		Agent: AgentConfig{
			Interval:        time.Hour,
			Retain:          30,
			Service:         "consul-snapshot",
			DeregisterAfter: 72 * time.Hour,
			LockKey:         "consul-snapshot/lock",
			MaxFailures:     3,
			BuildDate:       buildDate,
			Login: LoginConfig{
				Meta: make(map[string]string),
			},
		},
		Local: LocalLibrarianConfig{
			Path: ".",
		},
		S3: S3LibrarianConfig{
			KeyPrefix: "consul-snapshot",
			Endpoint:  os.Getenv("AWS_S3_ENDPOINT"),
		},
		AzureBlob: AzureBlobLibrarianConfig{
			Environment: "AZUREPUBLICCLOUD",
		},
		GCS: GCSLibrarianConfig{},
	}
}

// DecodeConfig decodes the contents of the reader and returns a human config
// structure, along with a bool that indicates if any snapshot_agent objects
// were found (it's not an error not to find one, but the returned structure
// will be nil).
func DecodeConfig(r io.Reader) (bool, *HumanConfig, error) {
	// Decode JSON into a raw interface.
	var raw interface{}
	dec := json.NewDecoder(r)
	if err := dec.Decode(&raw); err != nil {
		return false, nil, err
	}

	// See if we found a snapshot agent config in there. If not it's ok as
	// we ignore other configs we don't understand.
	obj, ok := raw.(map[string]interface{})
	if !ok {
		return false, nil, nil
	}
	agent, ok := obj["snapshot_agent"]
	if !ok {
		return false, nil, nil
	}

	// Load the structure into
	var result HumanConfig
	msdec, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook:  flags.ConfigDecodeHook,
		Result:      &result,
		ErrorUnused: true,
	})
	if err != nil {
		return true, nil, err
	}
	if err := msdec.Decode(agent); err != nil {
		return true, nil, err
	}
	return true, &result, nil
}

// MergeConfigPaths takes a list of config files or config directories and
// merges them on top of the given config.
func MergeConfigPaths(dst *Config, paths []string) error {
	if len(paths) == 0 {
		return nil
	}

	var found bool
	visitor := func(path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		fi, err := f.Stat()
		if err != nil {
			return err
		}
		if !strings.HasSuffix(fi.Name(), ".json") {
			return nil
		}
		if fi.Size() == 0 {
			return nil
		}

		ok, src, err := DecodeConfig(f)
		if err != nil {
			return err
		}

		if ok {
			MergeConfig(dst, src)
		}

		found = found || ok
		return nil
	}

	for _, path := range paths {
		if err := flags.Visit(path, visitor); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("no snapshot_agent objects found")
	}

	return nil
}

// MergeConfig merges a human config structure onto a config structure.
func MergeConfig(dst *Config, src *HumanConfig) {
	src.HTTPAddr.Merge(&dst.HTTPAddr)
	src.Token.Merge(&dst.Agent.Token)
	src.Datacenter.Merge(&dst.Datacenter)
	src.CAFile.Merge(&dst.CAFile)
	src.CAPath.Merge(&dst.CAPath)
	src.CertFile.Merge(&dst.CertFile)
	src.KeyFile.Merge(&dst.KeyFile)
	src.TLSServerName.Merge(&dst.TLSServerName)
	src.Login.AuthMethod.Merge(&dst.Agent.Login.AuthMethod)
	src.Login.BearerToken.Merge(&dst.Agent.Login.BearerToken)
	src.Login.BearerTokenFile.Merge(&dst.Agent.Login.BearerTokenFile)
	src.Login.Meta.Merge(dst.Agent.Login.Meta)
	src.Log.Level.Merge(&dst.Logger.LogLevel)
	src.Log.LogJSON.Merge(&dst.Logger.LogJSON)
	src.Log.EnableSyslog.Merge(&dst.Logger.EnableSyslog)
	src.Log.SyslogFacility.Merge(&dst.Logger.SyslogFacility)
	src.Snapshot.Interval.Merge(&dst.Agent.Interval)
	src.Snapshot.Retain.Merge(&dst.Agent.Retain)
	src.Snapshot.AllowStale.Merge(&dst.Agent.AllowStale)
	src.Snapshot.Service.Merge(&dst.Agent.Service)
	src.Snapshot.DeregisterAfter.Merge(&dst.Agent.DeregisterAfter)
	src.Snapshot.LockKey.Merge(&dst.Agent.LockKey)
	src.Snapshot.MaxFailures.Merge(&dst.Agent.MaxFailures)
	src.Snapshot.LocalScratchPath.Merge(&dst.Agent.LocalScratchPath)
	src.Local.Path.Merge(&dst.Local.Path)
	src.S3.AccessKeyID.Merge(&dst.S3.AccessKeyID)
	src.S3.SecretAccessKey.Merge(&dst.S3.SecretAccessKey)
	src.S3.SessionToken.Merge(&dst.S3.SessionToken)
	src.S3.IAMEndpoint.Merge(&dst.S3.IAMEndpoint)
	src.S3.RoleARN.Merge(&dst.S3.RoleARN)
	src.S3.RoleSessionName.Merge(&dst.S3.RoleSessionName)
	src.S3.WebIdentityTokenFile.Merge(&dst.S3.WebIdentityTokenFile)
	src.S3.STSEndpoint.Merge(&dst.S3.STSEndpoint)
	src.S3.Region.Merge(&dst.S3.Region)
	src.S3.Endpoint.Merge(&dst.S3.Endpoint)
	src.S3.Bucket.Merge(&dst.S3.Bucket)
	src.S3.KeyPrefix.Merge(&dst.S3.KeyPrefix)
	src.S3.StaticSnapshotName.Merge(&dst.S3.StaticSnapshotName)
	src.S3.ForcePathStyle.Merge(&dst.S3.ForcePathStyle)
	src.S3.ServerSideEncryption.Merge(&dst.S3.ServerSideEncryption)
	src.S3.EnableKMS.Merge(&dst.S3.EnableKMS)
	src.S3.KMSKey.Merge(&dst.S3.KMSKey)
	src.AzureBlob.AccountName.Merge(&dst.AzureBlob.AccountName)
	src.AzureBlob.AccountKey.Merge(&dst.AzureBlob.AccountKey)
	src.AzureBlob.ContainerName.Merge(&dst.AzureBlob.ContainerName)
	src.AzureBlob.Environment.Merge(&dst.AzureBlob.Environment)
	src.GCS.Bucket.Merge(&dst.GCS.Bucket)
	src.LicensePath.Merge(&dst.Agent.LicensePath)
}
