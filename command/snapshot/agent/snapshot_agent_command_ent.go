//go:build consulent

package agent

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/mitchellh/cli"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/consul/snapshot"
)

func New(ui cli.Ui, humanVersion string, shutdownCh <-chan struct{}) *cmd {
	ui = &cli.PrefixedUi{
		OutputPrefix: "==> ",
		InfoPrefix:   "    ",
		ErrorPrefix:  "==> ",
		Ui:           ui,
	}

	c := &cmd{UI: ui, humanVersion: humanVersion, shutdownCh: shutdownCh}
	c.init()
	return c
}

// cmd is a cli.Command implementation that is used to run a long-running
// process or one-shot batch process that takes periodic snapshots of a cluster
// and optionally pushes them to offsite storage, with rotation.
type cmd struct {
	UI           cli.Ui
	flags        *flag.FlagSet
	http         *flags.HTTPFlags
	help         string
	shutdownCh   <-chan struct{}
	humanVersion string

	// flags
	configDirsAndFiles flags.AppendSliceValue
	cmdConfig          snapshot.HumanConfig
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)

	// Config meta flags.
	c.flags.Var(&c.configDirsAndFiles, "config-file", "")
	c.flags.Var(&c.configDirsAndFiles, "config-dir", "")

	// Login flags.
	c.flags.Var(&c.cmdConfig.Login.AuthMethod, "login-auth-method", "")
	c.flags.Var(&c.cmdConfig.Login.BearerToken, "login-bearer-token", "")
	c.flags.Var(&c.cmdConfig.Login.BearerTokenFile, "login-bearer-token-file", "")
	c.flags.Var(&c.cmdConfig.Login.Meta, "login-meta", "")

	// Logging flags.
	c.flags.Var(&c.cmdConfig.Log.Level, "log-level", "")
	c.flags.Var(&c.cmdConfig.Log.LogJSON, "log-json", "")
	c.flags.Var(&c.cmdConfig.Log.EnableSyslog, "syslog", "")
	c.flags.Var(&c.cmdConfig.Log.SyslogFacility, "syslog-facility", "")

	// Snapshot agent flags.
	c.flags.Var(&c.cmdConfig.Snapshot.Interval, "interval", "")
	c.flags.Var(&c.cmdConfig.Snapshot.Retain, "retain", "")
	c.flags.Var(&c.cmdConfig.Snapshot.Service, "service", "")
	c.flags.Var(&c.cmdConfig.Snapshot.DeregisterAfter, "deregister-after", "")
	c.flags.Var(&c.cmdConfig.Snapshot.LockKey, "lock-key", "")
	c.flags.Var(&c.cmdConfig.Snapshot.MaxFailures, "max-failures", "")
	c.flags.Var(&c.cmdConfig.Snapshot.LocalScratchPath, "local-scratch-path", "")

	// Local librarian flags.
	c.flags.Var(&c.cmdConfig.Local.Path, "local-path", "")

	// S3 librarian flags.
	c.flags.Var(&c.cmdConfig.S3.AccessKeyID, "aws-access-key-id", "")
	c.flags.Var(&c.cmdConfig.S3.SecretAccessKey, "aws-secret-access-key", "")
	c.flags.Var(&c.cmdConfig.S3.SessionToken, "aws-session-token", "")
	c.flags.Var(&c.cmdConfig.S3.IAMEndpoint, "aws-iam-endpoint", "")
	c.flags.Var(&c.cmdConfig.S3.RoleARN, "aws-role-arn", "")
	c.flags.Var(&c.cmdConfig.S3.RoleSessionName, "aws-role-session-name", "")
	c.flags.Var(&c.cmdConfig.S3.WebIdentityTokenFile, "aws-web-identity-token-file", "")
	c.flags.Var(&c.cmdConfig.S3.STSEndpoint, "aws-sts-endpoint", "")
	c.flags.Var(&c.cmdConfig.S3.Region, "aws-s3-region", "")
	c.flags.Var(&c.cmdConfig.S3.Endpoint, "aws-s3-endpoint", "")
	c.flags.Var(&c.cmdConfig.S3.Bucket, "aws-s3-bucket", "")
	c.flags.Var(&c.cmdConfig.S3.KeyPrefix, "aws-s3-key-prefix", "")
	c.flags.Var(&c.cmdConfig.S3.ServerSideEncryption, "aws-s3-server-side-encryption", "")
	c.flags.Var(&c.cmdConfig.S3.StaticSnapshotName, "aws-s3-static-snapshot-name", "")
	c.flags.Var(&c.cmdConfig.S3.ForcePathStyle, "aws-s3-force-path-style", "")
	c.flags.Var(&c.cmdConfig.S3.EnableKMS, "aws-s3-enable-kms", "")
	c.flags.Var(&c.cmdConfig.S3.KMSKey, "aws-s3-kms-key", "")

	// Azure Blob librarian flags
	c.flags.Var(&c.cmdConfig.AzureBlob.AccountName, "azure-blob-account-name", "")
	c.flags.Var(&c.cmdConfig.AzureBlob.AccountKey, "azure-blob-account-key", "")
	c.flags.Var(&c.cmdConfig.AzureBlob.ContainerName, "azure-blob-container-name", "")
	c.flags.Var(&c.cmdConfig.AzureBlob.Environment, "azure-blob-environment", "Environment to use. Defaults to AZUREPUBLICCLOUD. Other valid environments are AZURECHINACLOUD, AZUREGERMANCLOUD and AZUREUSGOVERNMENTCLOUD.")
	c.flags.Var(&c.cmdConfig.AzureBlob.SvcPrincipalID, "azure-blob-service-principal-id", "")
	c.flags.Var(&c.cmdConfig.AzureBlob.SvcPrincipalSecret, "azure-blob-service-principal-secret", "")
	c.flags.Var(&c.cmdConfig.AzureBlob.TenantID, "azure-blob-tenant-id", "")

	// Google Cloud Storage librarian flags
	c.flags.Var(&c.cmdConfig.GCS.Bucket, "gcs-bucket", "")

	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	c.help = flags.Usage(help, c.flags)
}

// Run is the main work routine for the snapshot agent. This returns an error
// code with the results of running the agent, which will be plumbed to the exit
// code for the process. If you are not configured for one-shot mode this will
// block until interrupted.
func (c *cmd) Run(args []string) int {
	// Parse and validate the flags.
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	// Config precedence is default -> config file(s) -> CLI flags.
	config := snapshot.DefaultConfig()
	if err := snapshot.MergeConfigPaths(config, c.configDirsAndFiles); err != nil {
		c.UI.Error(fmt.Sprintf("Error reading config files: %v", err))
		return 1
	}

	// need to remember if storage cli flags were used so we can be specific
	// in the deprecation warning about whether it was flagged via CLI usage
	// or config file usage.
	storageUpdatedBy := ""
	if c.usingStorageCLIFlagsWithConfigFile() {
		storageUpdatedBy = snapshot.UpdatedByCLI
	}
	snapshot.MergeConfig(config, &c.cmdConfig, storageUpdatedBy)

	// Ensure the datacenter is always lowercased. The DNS endpoints automatically
	// lowercase all queries, and internally we expect DC1 and dc1 to be the same.
	config.Datacenter = strings.ToLower(config.Datacenter)

	gatedWriter := logging.GatedWriter{Writer: &cli.UiWriter{Ui: c.UI}}
	// Create the logger. This is shared with the Consul agent so logging
	// will be similar.
	logger, err := logging.Setup(config.Logger, &gatedWriter)
	if err != nil {
		c.UI.Error(err.Error())
		return 1
	}

	// Create the HTTP client.
	clientConf := config.ClientConfig(logger)
	c.http.MergeOntoConfig(clientConf)
	client, err := api.NewClient(clientConf)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connecting to Consul agent: %v", err))
		return 1
	}

	librarians, err := c.collectLibrarians(config, logger)
	if err != nil {
		c.UI.Error(err.Error())
		return 1
	}

	// Initialize the snapshot agent.
	agent, err := snapshot.NewAgent(&config.Agent, logger, client, clientConf, librarians)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error creating snapshot agent: %v", err))
		return 1
	}

	// Give a welcome message along with a synopsis of the config.
	c.UI.Output("Consul snapshot agent running!")
	c.UI.Info(fmt.Sprintf("         Version: %s", c.humanVersion))
	if config.Datacenter == "" {
		c.UI.Info(fmt.Sprintf("      Datacenter: (default)"))
	} else {
		c.UI.Info(fmt.Sprintf("      Datacenter: %q", config.Datacenter))
	}
	c.UI.Info(fmt.Sprintf("        Interval: %q", config.Agent.Interval))
	c.UI.Info(fmt.Sprintf("          Retain: %d", config.Agent.Retain))
	c.UI.Info(fmt.Sprintf("           Stale: %v", config.Agent.AllowStale))
	if config.Agent.LocalScratchPath != "" {
		c.UI.Info(fmt.Sprintf("   Local Scratch: %s", config.Agent.LocalScratchPath))
	} else {
		c.UI.Info(fmt.Sprintf("   Local Scratch: %s", os.TempDir()))
	}
	if config.Agent.Interval > 0 {
		c.UI.Info(fmt.Sprintf("            Mode: daemon"))
		c.UI.Info(fmt.Sprintf("         Service: %q", config.Agent.Service))
		c.UI.Info(fmt.Sprintf("Deregister After: %q", config.Agent.DeregisterAfter))
		c.UI.Info(fmt.Sprintf("        Lock Key: %q", config.Agent.LockKey))
		c.UI.Info(fmt.Sprintf("    Max Failures: %d", config.Agent.MaxFailures))
	} else {
		c.UI.Info(fmt.Sprintf("            Mode: one-shot"))
	}

	c.UI.Info(fmt.Sprintf("Snapshot Storage: %s", librarians[0].String()))
	for _, librarian := range librarians[1:] {
		c.UI.Info(fmt.Sprintf("                  %s", librarian.String()))
	}

	// Start flushing live logs since we are about to start the agent. All
	// output after this point should go to the logger, not the UI.
	c.UI.Info("")
	c.UI.Output("Log data will now stream in as it occurs:\n")
	gatedWriter.Flush()

	// Wait for the shutdown signal, then notify the snapshotter and wait
	// for it to clean up.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-c.shutdownCh
		logger.Info("Shutdown triggered, waiting for agent to clean up...")
		cancel()
	}()

	// Run the agent!
	if err := agent.Run(ctx); err != nil {
		logger.Error("Snapshot agent error", "error", err)
		return 1
	}

	return 0
}

func (c *cmd) usingStorageCLIFlagsWithConfigFile() bool {
	if len(c.configDirsAndFiles) == 0 {
		// Storage destination flags only deprecated when using config files
		return false
	}

	result := false
	for _, prefix := range []string{"local-path", "aws-", "azure-blob-", "gcs-"} {
		c.flags.Visit(func(f *flag.Flag) {
			if strings.HasPrefix(f.Name, prefix) {
				result = result || true
			}
		})
	}
	return result
}

func (c *cmd) collectLibrarians(config *snapshot.Config, logger hclog.Logger) ([]snapshot.Librarian, error) {
	// true when either filled from config file or cli flag(s)
	usingDeprecatedDest := false

	// storage cli flags are only deprecated when used with config file(s) since it
	// implies usage of a deprecated top level snapshot destination in the config file.
	deprecatedCLIPrefix := ""

	// count before adding any possible deprecated top-level destination to backup_destinations
	usingMultiDest := (len(config.BackupDestinations.LocalConfigs) +
		len(config.BackupDestinations.AzureBlobConfigs) +
		len(config.BackupDestinations.S3Configs) +
		len(config.BackupDestinations.GCSConfigs)) > 0

	usingConfigFiles := len(c.configDirsAndFiles) > 0

	if config.S3.Bucket != "" || config.S3.Region != "" {
		usingDeprecatedDest = true
		if config.S3.LastUpdatedBy == snapshot.UpdatedByCLI {
			deprecatedCLIPrefix = "aws-"
		}
		config.BackupDestinations.S3Configs = append(config.BackupDestinations.S3Configs, config.S3)
	} else if config.AzureBlob.ContainerName != "" {
		usingDeprecatedDest = true
		if config.AzureBlob.LastUpdatedBy == snapshot.UpdatedByCLI {
			deprecatedCLIPrefix = "azure-blob-"
		}
		config.BackupDestinations.AzureBlobConfigs = append(config.BackupDestinations.AzureBlobConfigs, config.AzureBlob)
	} else if config.GCS.Bucket != "" {
		usingDeprecatedDest = true
		if config.GCS.LastUpdatedBy == snapshot.UpdatedByCLI {
			deprecatedCLIPrefix = "gcs-"
		}
		config.BackupDestinations.GCSConfigs = append(config.BackupDestinations.GCSConfigs, config.GCS)
	} else if config.Local.Path != "" {
		usingDeprecatedDest = true
		if config.Local.LastUpdatedBy == snapshot.UpdatedByCLI {
			deprecatedCLIPrefix = "local-path"
		}
		config.BackupDestinations.LocalConfigs = append(config.BackupDestinations.LocalConfigs, config.Local)
	}

	// first, catch invalid usage
	if usingDeprecatedDest && usingMultiDest {
		if deprecatedCLIPrefix == "" {
			return nil, fmt.Errorf("Cannot use a top-level single snapshot destination with backup_destinations. Move the top-level snapshot destination to backup_destinations.")
		} else {
			return nil, fmt.Errorf("Cannot use -%s* snapshot destination CLI flags with backup_destinations in the config file. Use either a deprecated single top-level snapshot destination with CLI flags or encode the command line flags in the backup_destinations config file object.", deprecatedCLIPrefix)
		}
	}

	// second, warn on deprecated usage
	if usingDeprecatedDest && usingConfigFiles {
		if deprecatedCLIPrefix != "" {
			c.flags.Visit(func(f *flag.Flag) {
				if strings.HasPrefix(f.Name, deprecatedCLIPrefix) {
					c.UI.Warn(fmt.Sprintf("The storage destination CLI flag -%s is deprecated when using config files and will be removed in a future release. Use the backup_destinations config file object instead.", f.Name))
				}
			})
		} else {
			c.UI.Warn("Using a single top-level snapshot destination is deprecated. Use the backup_destinations config file object instead.")
		}
	}

	librarians := []snapshot.Librarian{}
	for _, localConfig := range config.BackupDestinations.LocalConfigs {
		localConfig := localConfig
		librarian, err := snapshot.NewLocalLibrarian(&localConfig, logger)
		if err != nil {
			return nil, err
		}
		librarians = append(librarians, librarian)
	}
	for _, s3Config := range config.BackupDestinations.S3Configs {
		s3Config := s3Config
		librarian, err := snapshot.NewS3Librarian(&s3Config, logger)
		if err != nil {
			return nil, err
		}
		librarians = append(librarians, librarian)
	}
	for _, azureBlobConfig := range config.BackupDestinations.AzureBlobConfigs {
		azureBlobConfig := azureBlobConfig
		librarian, err := snapshot.NewAzureBlobLibrarian(&azureBlobConfig, logger)
		if err != nil {
			return nil, err
		}
		librarians = append(librarians, librarian)
	}
	for _, gcsConfig := range config.BackupDestinations.GCSConfigs {
		gcsConfig := gcsConfig
		librarian, err := snapshot.NewGCSLibrarian(&gcsConfig, logger)
		if err != nil {
			return nil, err
		}
		librarians = append(librarians, librarian)
	}

	if len(librarians) == 0 {
		// No destination configured -> use local storage
		localConfig := snapshot.DefaultLocalLibrarianConfig()
		librarian, err := snapshot.NewLocalLibrarian(localConfig, logger)
		if err != nil {
			return nil, err
		}
		librarians = append(librarians, librarian)
	}
	return librarians, nil
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, nil)
}

const synopsis = "Periodically saves snapshots of Consul server state"
const help = `
Usage: consul snapshot agent [options]

  The snapshot agent takes snapshots of the state of the Consul servers and
  saves them locally, or pushes them to optional remote storage services.

  The agent can be run as a long-running daemon process or in a one-shot mode
  from a batch job. As a long-running daemon, the agent will perform a leader
  election so multiple processes can be run in a highly available fashion with
  automatic failover. In daemon mode, the agent will also register itself with
  Consul as a service, along with health checks that show the agent is alive
  and able to take snapshots.

  If ACLs are enabled, a management token must be supplied in order to perform
  snapshot operations.

  For a full list of options and examples, please see the Consul documentation.

Config File Options:

  -config-dir             Directory to look for JSON config files. Files will be
                          read in alphabetical order and must end with the
                          extension ".json". This won't recursively descend
                          directories. This can be specified multiple times on
                          the command line.

  -config-file            File to read JSON configuration from. Files must end
                          with the extension ".json". This can be specified
                          multiple times on the command line.

  Config files referenced using -config-dir and -config-file have the following
  format (shown populated with default values):

  Multiple snapshot storage destinations can be configured in the backup_destinations
  object. See the example below with default values:

  {
    "snapshot_agent": {
      "http_addr": "127.0.0.1:8500",
      "token": "",
      "datacenter": "",
      "ca_file": "",
      "ca_path": "",
      "cert_file": "",
      "key_file": "",
      "tls_server_name": "",
      "login": {
        "auth_method": "",
        "bearer_token": "",
        "bearer_token_file": "",
        "meta": {},
      },
      "log": {
        "level": "INFO",
        "enable_syslog": false,
        "syslog_facility": "LOCAL0"
      },
      "snapshot": {
        "interval": "1h",
        "retain": 30,
        "stale": false,
        "service": "consul-snapshot",
        "deregister_after": "72h",
        "lock_key": "consul-snapshot/lock",
        "max_failures": 3
      },
      "backup_destinations": {
        "local_storage": [
          {
            "path": "."
          }
        ],
        "aws_storage": [
          {
            "access_key_id": "",
            "secret_access_key": "",
            "session_token": "",
            "iam_endpoint": "",
            "role_arn": "",
            "role_session_name": "",
            "web_identity_token_file": "",
            "sts_endpoint": "",
            "s3_region": "",
            "s3_endpoint": "",
            "s3_bucket": "",
            "s3_key_prefix": "consul-snapshot"
          }
        ],
        "azure_blob_storage": [
          {
            "account_name": "",
            "account_key": "",
            "container_name": "",
            "service_principal_id": "",
            "service_principal_secret": "",
            "tenant_id": ""
          },
        ],
        "google_storage": [
          {
            "bucket": ""
          }
        ]
      }
    }
  }

  The single top-level snapshot storage destination is deprecated. Use the
  backup_destinations object above instead. Also note that storage destination
  command line options, any that begin with "-local-path", "-aws, "-azure-blob"
  or "-gcs", are also deprecated and will not be applied to storage locations in
  the backup_destinations object.

  All fields are optional, and config files without a snapshot_agent object will
  be ignored. At least one config file needs to have a snapshot_agent object, or
  the snapshot agent will fail to start.

Snapshot Options:

  -interval               Interval at which to perform snapshots as a time with
                          a unit suffix, which can be "s", "m", "h" for seconds,
                          minutes, or hours. If 0 is provided, the agent will
                          take a single snapshot and then exit, which is useful
                          for running snapshots via batch jobs. Defaults to "1h".

  -lock-key               A prefix in Consul's key-value store used to coordinate
                          between different instances of the snapshot agent in
                          order to only have one active instance at a time. For
                          highly available operation of the snapshot agent,
                          simply run multiple instances. All instances must be
                          configured with the same lock key in order to properly
                          coordinate. Defaults to "consul-snapshot/lock".

  -max-failures           Number of snapshot failures after which the snapshot
                          agent will give up leadership. In a highly available
                          operation with multiple snapshot agents available, this
                          gives another agent a chance to take over if an agent
                          is experiencing issues, such as running out of disk
                          space for snapshots. Defaults to 3.

  -retain                 Number of snapshots to retain. After each snapshot is
                          taken, the oldest snapshots will start to be deleted
                          in order to retain at most this many snapshots. If
                          this is set to 0, the agent will not perform this and
                          snapshots will accumulate forever. Defaults to 30.

  -local-scratch-path     Location to store all temporary snapshots in prior to
                          sending them off to the configured storage backend.
                          If not configured the system temporary directory will
                          be used.

Agent Options:

  -deregister-after           An interval, after which if the agent is unhealthy it
                              will be automatically deregistered from Consul service.
                              discovery. This is a time with a unit suffix, which
                              can be "s", "m", "h" for seconds, minutes, or hours.
                              If 0 is provided, this will be disabled. Defaults to "72h".

  -log-level                  Controls verbosity of snapshot agent logs. Valid options
                              are "TRACE", "DEBUG", "INFO", "WARN", "ERR". Defaults
                              to "INFO".

  -log-json                   Output logs in JSON format. Defaults to false.

  -service                    The service name to used when registering the agent
                              with Consul. Registering helps monitor running agents
                              and the leader registers an additional health check to
                              monitor that snapshots are taking place. Defaults to
                              "consul-snapshot".

  -syslog                     This enables forwarding logs to syslog. Defaults to
                              false.

  -syslog-facility            Sets the facility to use for forwarding logs to syslog.
                              Defaults to "LOCAL0".

  -login-auth-method          Auth method name to use to log into Consul. If provided,
                              the token obtained with this auth method
                              will be used instead of a static token if it is provided.
                              Currently, only "kubernetes" auth method type is supported.

  -login-bearer-token         Bearer token to use to log into Consul. Used only
                              if -login-auth-method is set.
  
  -login-bearer-token-file    A file container bearer token to use for logging into Consul.
                              -login-bearer-token is ignored if this flag is provided.

  -login-meta                 Metadata to set on the token, formatted as key=value.
                              This flag may be provided multiple times.

Local Storage Options:
  Deprecated when used with a top-level 'local_storage' destination in a config file.

  This option cannot be used with 'backup_destinations' in a config file.

  -local-path             Location to store snapshots locally. The default
                          behavior of the snapshot agent is to store snapshots
                          locally in this directory. Defaults to "." to use the
                          current working directory. If an alternate storage
                          option is configured, then local storage will be
                          disabled and this option will be ignored.

S3 Storage Options:
  Deprecated when used with a top-level 'aws_storage' destination in a config file.

  These options cannot be used with 'backup_destinations' in a config file.
  Note that despite the AWS references, any S3-compatible endpoint can be specified with '-aws-s3-endpoint'.

  -aws-access-key-id      These arguments supply static authentication information for
  -aws-secret-access-key  connecting to S3. These may also be supplied using
  -aws-session-token      the following alternative methods:

                          - AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, and
                            AWS_SESSION_TOKEN environment variables
                          - A credentials file (~/.aws/credentials or the file at
                            the path specified by the AWS_SHARED_CREDENTIALS_FILE
                            environment variable)
                          - ECS task role metadata (container-specific)
                          - EC2 instance role metadata

  -aws-iam-endpoint       IAM endpoint to use when authenticating with static credentials.
                          Defaults to the global IAM endpoint.

  -aws-role-arn                 These arguments are used to obtain temporary credentials
  -aws-role-session-name        by assuming an IAM role. These may also be supplied using
  -aws-web-identity-token-file  the following alternative methods:

                                - AWS_ROLE_ARN, AWS_ROLE_SESSION_NAME, and
                                  AWS_WEB_IDENTITY_TOKEN_FILE environment variables.
                                - A credentials file (~/.aws/credentials or the file at
                                  the path specified by the AWS_SHARED_CREDENTIALS_FILE
                                  environment variable)

  -aws-sts-endpoint       STS endpoint to use for obtaining temporary credentials.
                          Defaults to the global STS endpoint.

  -aws-s3-bucket          S3 bucket to use. Required for S3 storage, and setting
                          this disables local storage.

  -aws-s3-key-prefix      Prefix to use for snapshot files in S3. Defaults to
                          "consul-snapshot".

  -aws-s3-region          S3 region to use. Required for S3 storage.

  -aws-s3-endpoint        S3 endpoint to use. Can also be specified using the
                          AWS_S3_ENDPOINT environment variable. Defaults to
                          the regional S3 endpoint.

  -aws-s3-server-side-encryption  Enables server side encryption with AES-256,
                                  when storing snapshots to S3. Defaults to false.

  -aws-s3-static-snapshot-name    Static file name to use for snapshot files. If
                                  this is set, snapshots are always saved with the
                                  same name, and are not versioned or rotated.

  -aws-force-path-style           Enables path style addressing for S3 buckets instead of the default virtual style

  -aws-s3-enable-kms              Enables using Amazon KMS for encrypting snapshots

  -aws-s3-kms-key                 Optional KMS key to use, if this is not set the default KMS key will be used.

Azure Blob Storage Options (Note: Non-Solaris platforms only):
  Deprecated when used with a top-level 'azure_blob_storage' destination in a config file.

  These option cannot be used with 'backup_destinations' in a config file.

  -azure-blob-account-name       These arguments supply authentication information
  -azure-blob-account_key        for connecting to Azure Blob storage. The account name
  -azure-blob-spn-id             is always required. You must provide either the account
  -azure-blob-spn-secret         key or a Service Principal (SPN) ID + secret pair.

  -azure-blob-container-name     Container to use. Required for Azure blob storage, and setting this
                                        disables local storage.
  -azure-blob-environment        Environment to use. Defaults to AZUREPUBLICCLOUD. Other valid environments are 
                                        AZURECHINACLOUD, AZUREGERMANCLOUD and AZUREUSGOVERNMENTCLOUD.

Google Storage Options:
  Deprecated when used with a top-level 'google_storage' destination in a config file.

  This option cannot be used with 'backup_destinations' in a config file.

  -gcs-bucket       The name of the bucket.
`
