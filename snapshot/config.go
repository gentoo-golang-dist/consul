package snapshot

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/configutil"
	"github.com/hashicorp/consul/logger"
	"github.com/mitchellh/mapstructure"
)

// Config specifies the complete configuration for a snapshot agent.
type Config struct {
	HTTPAddr      string
	Token         string
	Datacenter    string
	CAFile        string
	CAPath        string
	CertFile      string
	KeyFile       string
	TLSServerName string
	Logger        logger.Config
	Agent         AgentConfig
	Local         LocalLibrarianConfig
	S3            S3LibrarianConfig
}

func (c *Config) ClientConfig() *api.Config {
	conf := api.DefaultConfig()

	if c.HTTPAddr != "" {
		conf.Address = c.HTTPAddr
	}
	if c.Token != "" {
		conf.Token = c.Token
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
	HTTPAddr      configutil.StringValue `mapstructure:"http_addr"`
	Token         configutil.StringValue `mapstructure:"token"`
	Datacenter    configutil.StringValue `mapstructure:"datacenter"`
	CAFile        configutil.StringValue `mapstructure:"ca_file"`
	CAPath        configutil.StringValue `mapstructure:"ca_path"`
	CertFile      configutil.StringValue `mapstructure:"cert_file"`
	KeyFile       configutil.StringValue `mapstructure:"key_file"`
	TLSServerName configutil.StringValue `mapstructure:"tls_server_name"`
	Log           struct {
		Level          configutil.StringValue `mapstructure:"level"`
		EnableSyslog   configutil.BoolValue   `mapstructure:"enable_syslog"`
		SyslogFacility configutil.StringValue `mapstructure:"syslog_facility"`
	} `mapstructure:"log"`
	Snapshot struct {
		Interval        configutil.DurationValue `mapstructure:"interval"`
		Retain          configutil.UintValue     `mapstructure:"retain"`
		AllowStale      configutil.BoolValue     `mapstructure:"stale"`
		Service         configutil.StringValue   `mapstructure:"service"`
		DeregisterAfter configutil.DurationValue `mapstructure:"deregister_after"`
		LockKey         configutil.StringValue   `mapstructure:"lock_key"`
		MaxFailures     configutil.UintValue     `mapstructure:"max_failures"`
	} `mapstructure:"snapshot"`
	Local struct {
		Path configutil.StringValue `mapstructure:"path"`
	} `mapstructure:"local_storage"`
	S3 struct {
		AccessKeyID          configutil.StringValue `mapstructure:"access_key_id"`
		SecretAccessKey      configutil.StringValue `mapstructure:"secret_access_key"`
		Region               configutil.StringValue `mapstructure:"s3_region"`
		Bucket               configutil.StringValue `mapstructure:"s3_bucket"`
		KeyPrefix            configutil.StringValue `mapstructure:"s3_key_prefix"`
		ServerSideEncryption configutil.BoolValue   `mapstructure:"s3_server_side_encryption"`
		StaticSnapshotName   configutil.StringValue `mapstructure:"s3_static_snapshot_name"`
	} `mapstructure:"aws_storage"`
}

// DefaultConfig returns a default configuration for the snapshot agent.
func DefaultConfig() *Config {
	defaultHTTPAddr := os.Getenv(api.HTTPAddrEnvName)
	if defaultHTTPAddr == "" {
		defaultHTTPAddr = "127.0.0.1:8500"
	}

	return &Config{
		HTTPAddr: defaultHTTPAddr,
		Logger: logger.Config{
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
		},
		Local: LocalLibrarianConfig{
			Path: ".",
		},
		S3: S3LibrarianConfig{
			KeyPrefix: "consul-snapshot",
		},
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
		DecodeHook:  configutil.ConfigDecodeHook,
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
		if err := configutil.Visit(path, visitor); err != nil {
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
	src.Token.Merge(&dst.Token)
	src.Datacenter.Merge(&dst.Datacenter)
	src.CAFile.Merge(&dst.CAFile)
	src.CAPath.Merge(&dst.CAPath)
	src.CertFile.Merge(&dst.CertFile)
	src.KeyFile.Merge(&dst.KeyFile)
	src.TLSServerName.Merge(&dst.TLSServerName)
	src.Log.Level.Merge(&dst.Logger.LogLevel)
	src.Log.EnableSyslog.Merge(&dst.Logger.EnableSyslog)
	src.Log.SyslogFacility.Merge(&dst.Logger.SyslogFacility)
	src.Snapshot.Interval.Merge(&dst.Agent.Interval)
	src.Snapshot.Retain.Merge(&dst.Agent.Retain)
	src.Snapshot.AllowStale.Merge(&dst.Agent.AllowStale)
	src.Snapshot.Service.Merge(&dst.Agent.Service)
	src.Snapshot.DeregisterAfter.Merge(&dst.Agent.DeregisterAfter)
	src.Snapshot.LockKey.Merge(&dst.Agent.LockKey)
	src.Snapshot.MaxFailures.Merge(&dst.Agent.MaxFailures)
	src.Local.Path.Merge(&dst.Local.Path)
	src.S3.AccessKeyID.Merge(&dst.S3.AccessKeyID)
	src.S3.SecretAccessKey.Merge(&dst.S3.SecretAccessKey)
	src.S3.Region.Merge(&dst.S3.Region)
	src.S3.Bucket.Merge(&dst.S3.Bucket)
	src.S3.KeyPrefix.Merge(&dst.S3.KeyPrefix)
	src.S3.StaticSnapshotName.Merge(&dst.S3.StaticSnapshotName)
	src.S3.ServerSideEncryption.Merge(&dst.S3.ServerSideEncryption)
}
