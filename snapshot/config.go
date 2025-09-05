//go:build consulent

package snapshot

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mitchellh/mapstructure"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/consul/version"
)

const (
	// Possible values for the updatedBy parameter to MergeConfig
	UpdatedByCLI  = "cli"
	UpdatedByFile = "file"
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

	// Deprecated single destination configurations for backwards compatibility.
	Local     LocalLibrarianConfig
	S3        S3LibrarianConfig
	AzureBlob AzureBlobLibrarianConfig
	GCS       GCSLibrarianConfig

	BackupDestinations BackupDestinations
}

type BackupDestinations struct {
	LocalConfigs     []LocalLibrarianConfig
	S3Configs        []S3LibrarianConfig
	AzureBlobConfigs []AzureBlobLibrarianConfig
	GCSConfigs       []GCSLibrarianConfig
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
		LocalScratchPath flags.StringValue   `mapstructure:"local_scratch_path"` // TODO(ce): add website docs for this knob
	} `mapstructure:"snapshot"`
	LicensePath flags.StringValue `mapstructure:"license_path"`

	// Deprecated single destination configurations for backwards compatibility.
	Local     Local     `mapstructure:"local_storage"`
	S3        S3        `mapstructure:"aws_storage"`
	AzureBlob AzureBlob `mapstructure:"azure_blob_storage"`
	GCS       GCS       `mapstructure:"google_storage"`

	BackupDestinations HumanBackupDestinations `mapstructure:"backup_destinations"`
}

type Local struct {
	Path flags.StringValue `mapstructure:"path"`
}

func (l *Local) Merge(dst *LocalLibrarianConfig, updatedBy string) {
	l.Path.Merge(&dst.Path)
	dst.LastUpdatedBy = updatedBy
}

type S3 struct {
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
}

func (s *S3) Merge(dst *S3LibrarianConfig, updatedBy string) {
	s.AccessKeyID.Merge(&dst.AccessKeyID)
	s.SecretAccessKey.Merge(&dst.SecretAccessKey)
	s.SessionToken.Merge(&dst.SessionToken)
	s.IAMEndpoint.Merge(&dst.IAMEndpoint)
	s.RoleARN.Merge(&dst.RoleARN)
	s.RoleSessionName.Merge(&dst.RoleSessionName)
	s.WebIdentityTokenFile.Merge(&dst.WebIdentityTokenFile)
	s.STSEndpoint.Merge(&dst.STSEndpoint)
	s.Region.Merge(&dst.Region)
	s.Endpoint.Merge(&dst.Endpoint)
	s.Bucket.Merge(&dst.Bucket)
	s.KeyPrefix.Merge(&dst.KeyPrefix)
	s.StaticSnapshotName.Merge(&dst.StaticSnapshotName)
	s.ForcePathStyle.Merge(&dst.ForcePathStyle)
	s.ServerSideEncryption.Merge(&dst.ServerSideEncryption)
	s.EnableKMS.Merge(&dst.EnableKMS)
	s.KMSKey.Merge(&dst.KMSKey)
	dst.LastUpdatedBy = updatedBy
}

type AzureBlob struct {
	AccountName        flags.StringValue `mapstructure:"account_name"`
	AccountKey         flags.StringValue `mapstructure:"account_key"`
	ContainerName      flags.StringValue `mapstructure:"container_name"`
	Environment        flags.StringValue `mapstructure:"environment"`
	SvcPrincipalID     flags.StringValue `mapstructure:"service_principal_id"`
	SvcPrincipalSecret flags.StringValue `mapstructure:"service_principal_secret"`
	TenantID           flags.StringValue `mapstructure:"tenant_id"`
}

func (a *AzureBlob) Merge(dst *AzureBlobLibrarianConfig, updatedBy string) {
	a.AccountName.Merge(&dst.AccountName)
	a.AccountKey.Merge(&dst.AccountKey)
	a.ContainerName.Merge(&dst.ContainerName)
	a.Environment.Merge(&dst.Environment)
	a.SvcPrincipalID.Merge(&dst.SvcPrincipalID)
	a.SvcPrincipalSecret.Merge(&dst.SvcPrincipalSecret)
	a.TenantID.Merge(&dst.TenantID)
	dst.LastUpdatedBy = updatedBy
}

type GCS struct {
	Bucket flags.StringValue `mapstructure:"bucket"`
}

func (g *GCS) Merge(dst *GCSLibrarianConfig, updatedBy string) {
	g.Bucket.Merge(&dst.Bucket)
	dst.LastUpdatedBy = updatedBy
}

type HumanBackupDestinations struct {
	LocalStorage  []Local     `mapstructure:"local_storage"`
	AWSStorage    []S3        `mapstructure:"aws_storage"`
	AzureStorage  []AzureBlob `mapstructure:"azure_blob_storage"`
	GoogleStorage []GCS       `mapstructure:"google_storage"`
}

func (d *HumanBackupDestinations) Merge(dst *BackupDestinations) {
	for _, local := range d.LocalStorage {
		localConfig := &LocalLibrarianConfig{}
		local.Merge(localConfig, UpdatedByFile)
		dst.LocalConfigs = append(dst.LocalConfigs, *localConfig)
	}
	for _, s3 := range d.AWSStorage {
		s3Config := &S3LibrarianConfig{}
		s3.Merge(s3Config, UpdatedByFile)
		dst.S3Configs = append(dst.S3Configs, *s3Config)
	}
	for _, azureBlob := range d.AzureStorage {
		azureBlobConfig := &AzureBlobLibrarianConfig{}
		azureBlob.Merge(azureBlobConfig, UpdatedByFile)
		dst.AzureBlobConfigs = append(dst.AzureBlobConfigs, *azureBlobConfig)
	}
	for _, gcs := range d.GoogleStorage {
		gcsConfig := &GCSLibrarianConfig{}
		gcs.Merge(gcsConfig, UpdatedByFile)
		dst.GCSConfigs = append(dst.GCSConfigs, *gcsConfig)
	}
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
	}
}

func DefaultLocalLibrarianConfig() *LocalLibrarianConfig {
	return &LocalLibrarianConfig{
		Path: ".",
	}
}

func DefaultS3LibrarianConfig() *S3LibrarianConfig {
	return &S3LibrarianConfig{
		KeyPrefix: "consul-snapshot",
		Endpoint:  os.Getenv("AWS_S3_ENDPOINT"),
	}
}

func DefaultAzureBlobLibrarianConfig() *AzureBlobLibrarianConfig {
	return &AzureBlobLibrarianConfig{
		Environment: "AZUREPUBLICCLOUD",
	}
}

func DefaultGCSLibrarianConfig() *GCSLibrarianConfig {
	return &GCSLibrarianConfig{}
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
			MergeConfig(dst, src, UpdatedByFile)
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
// updatedBy is used to track the source of the configuration to inform
// deprecation warnings about storage destinations. It should either be
// "cli" or "file"
func MergeConfig(dst *Config, src *HumanConfig, updatedBy string) {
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

	src.LicensePath.Merge(&dst.Agent.LicensePath)

	src.Local.Merge(&dst.Local, updatedBy)
	src.S3.Merge(&dst.S3, updatedBy)
	src.AzureBlob.Merge(&dst.AzureBlob, updatedBy)
	src.GCS.Merge(&dst.GCS, updatedBy)
	src.BackupDestinations.Merge(&dst.BackupDestinations)
}
