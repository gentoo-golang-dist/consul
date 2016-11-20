package snapshot_agent

import (
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command"
	"github.com/hashicorp/consul/logger"
	"github.com/hashicorp/consul/snapshot"
	"github.com/mitchellh/cli"
)

// SnapshotAgentCommand is a Command implementation that is used to run a
// long-running process that takes periodic snapshots of a cluster and
// optionally pushes them to offsite storage.
type SnapshotAgentCommand struct {
	ShutdownCh   <-chan struct{}
	Ui           cli.Ui
	HumanVersion string
}

// Help returns information about this command's configuration and usage.
func (c *SnapshotAgentCommand) Help() string {
	helpText := `
Usage: consul snapshot agent [options]

  The snapshot agent takes snapshots of the state of the Consul servers and
  saves them locally, or pushes them to an optional remote storage service.

  The agent can be run as a long-running daemon process or in a one-shot mode
  from a batch job. As a long-running daemon, the agent will perform a leader
  election so multiple processes can be run in a highly available fashion with
  automatic failover. In daemon mode, the agent will also register itself with
  Consul as a service, along with health checks that show the agent is alive
  and able to take snapshots.

  If ACLs are enabled, a management token must be supplied in order to perform
  snapshot operations.

  For a full list of options and examples, please see the Consul documentation.

API Options:

  -http-addr=<addr>       Address of the Consul agent with the port. This can
                          be an IP address or DNS address, but it must include
                          the port. This can also be specified via the
                          CONSUL_HTTP_ADDR environment variable. The default
                          value is 127.0.0.1:8500.

  -datacenter=<name>      Name of the datacenter to query. If unspecified, the
                          query will default to the datacenter of the Consul
                          agent at the HTTP address.

  -token=<value>          ACL token to use in the request. This can also be
                          specified via the CONSUL_HTTP_TOKEN environment
                          variable. If unspecified, the query will default to
                          the token of the Consul agent at the HTTP address.

  -stale                  Permit any Consul server (non-leader) to respond to
                          this request. This allows for lower latency and higher
                          throughput, but can result in stale data. This option
                          has no effect on non-read operations. The default
                          value is false.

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

Agent Options:

  -deregister-after       An interval, after which if the agent is unhealthy it
                          will be automatically deregistered from Consul service.
                          discovery. This is a time with a unit suffix, which
                          can be "s", "m", "h" for seconds, minutes, or hours.
                          If 0 is provided, this will be disabled. Defaults to "72h".

  -log-level              Controls verbosity of snapshot agent logs. Valid options
                          are "TRACE", "DEBUG", "INFO", "WARN", "ERR". Defaults
                          to "INFO".

  -service                The service name to used when registering the agent
                          with Consul. Registering helps monitor running agents
                          and the leader registers an additional health check to
                          monitor that snapshots are taking place. Defaults to
                          "consul-snapshot".

  -syslog                 This enables forwarding logs to syslog. Defaults to
                          false.

  -syslog-facility        Sets the facility to use for forwarding logs to syslog.
                          Defaults to "LOCAL0".
Local Storage Options:

  -local-path             Location to store snapshots locally. The default
                          behavior of the snapshot agent is to store snapshots
                          locally in this directory. Defaults to "." to use the
                          current working directory. If an alternate storage
                          option is configured, then local storage will be
                          disabled and this option will be ignored.

Amazon S3 Storage Options:

  -aws-access-key-id      These arguments supply authentication information for
  -aws-secret-access-key  connecting to AWS. These may also be supplied using
                          the following alternative methods:

                          - AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY environment
                            variables
                          - A credentials file (~/.aws/credentials or the file at
                            the path specified by the AWS_SHARED_CREDENTIALS_FILE
                            environment variable)
                          - ECS task role metadata (container-specific)
                          - EC2 instance role metadata

  -aws-s3-bucket          S3 bucket to use. Required for S3 storage, and setting
                          this disables local storage.

  -aws-s3-key-prefix      Prefix to use for snapshot files in S3. Defaults to
                          "consul-snapshot".

  -aws-s3-region          S3 region to use. Required for S3 storage.
`

	return strings.TrimSpace(helpText)
}

// Synopsis returns a one line description of the command for higher-level
// summaries of available commands.
func (c *SnapshotAgentCommand) Synopsis() string {
	return "Periodically saves snapshots of Consul server state"
}

// SnapshotAgentConfig allows configuring the agent via config files.
type SnapshotAgentConfig struct {
	log logger.Config
}

// Run is the main work routine for the snapshot agent. This returns an error
// code with the results of running the agent, which will be plumbed to the exit
// code for the process. If you are not configured for one-shot mode this will
// block until interrupted.
func (c *SnapshotAgentCommand) Run(args []string) int {
	c.Ui = &cli.PrefixedUi{
		OutputPrefix: "==> ",
		InfoPrefix:   "    ",
		ErrorPrefix:  "==> ",
		Ui:           c.Ui,
	}

	cmdFlags := flag.NewFlagSet("get", flag.ContinueOnError)
	cmdFlags.Usage = func() { c.Ui.Output(c.Help()) }

	// Consul client flags.
	httpAddr := command.HTTPAddrFlag(cmdFlags)
	token := cmdFlags.String("token", "", "")
	datacenter := cmdFlags.String("datacenter", "", "")

	// Logging flags.
	loggerConfig := &logger.Config{}
	cmdFlags.StringVar(&loggerConfig.LogLevel, "log-level", "INFO", "")
	cmdFlags.BoolVar(&loggerConfig.EnableSyslog, "syslog", false, "")
	cmdFlags.StringVar(&loggerConfig.SyslogFacility, "syslog-facility", "LOCAL0", "")

	// Snapshot agent flags.
	agentConfig := &snapshot.AgentConfig{}
	cmdFlags.DurationVar(&agentConfig.Interval, "interval", time.Hour, "")
	cmdFlags.UintVar(&agentConfig.Retain, "retain", 30, "")
	cmdFlags.BoolVar(&agentConfig.AllowStale, "stale", false, "")
	cmdFlags.StringVar(&agentConfig.Service, "service", "consul-snapshot", "")
	cmdFlags.DurationVar(&agentConfig.DeregisterAfter, "deregister-after", 72*time.Hour, "")
	cmdFlags.StringVar(&agentConfig.LockKey, "lock-key", "consul-snapshot/lock", "")
	cmdFlags.UintVar(&agentConfig.MaxFailures, "max-failures", 3, "")

	// Local librarian flags.
	localConfig := &snapshot.LocalLibrarianConfig{}
	cmdFlags.StringVar(&localConfig.Path, "local-path", ".", "")

	// S3 librarian flags.
	s3Config := &snapshot.S3LibrarianConfig{}
	cmdFlags.StringVar(&s3Config.AccessKeyID, "aws-access-key-id", "", "")
	cmdFlags.StringVar(&s3Config.SecretAccessKey, "aws-secret-access-key", "", "")
	cmdFlags.StringVar(&s3Config.Region, "aws-s3-region", "", "")
	cmdFlags.StringVar(&s3Config.Bucket, "aws-s3-bucket", "", "")
	cmdFlags.StringVar(&s3Config.KeyPrefix, "aws-s3-key-prefix", "consul-snapshot", "")

	// Parse and validate the flags.
	if err := cmdFlags.Parse(args); err != nil {
		return 1
	}

	// Make sure they specify both required S3 args, otherwise there will be
	// a confusing low-level error from the AWS client.
	if (s3Config.Region == "") != (s3Config.Bucket == "") {
		c.Ui.Error("S3 requires -aws-s3-region and -aws-s3-bucket to both be set")
		return 1
	}

	// Create the logger. This is shared with the Consul agent so logging
	// will be similar.
	_, gatedWriter, _, logOutput, ok := logger.Setup(loggerConfig, c.Ui)
	if !ok {
		return 1
	}
	logger := log.New(logOutput, "", log.LstdFlags)

	// Create the HTTP client.
	apiConfig := api.DefaultConfig()
	if *httpAddr != "" {
		apiConfig.Address = *httpAddr
	}
	if *token != "" {
		apiConfig.Token = *token
	}
	apiConfig.Datacenter = *datacenter
	client, err := api.NewClient(apiConfig)
	if err != nil {
		c.Ui.Error(fmt.Sprintf("Error connecting to Consul agent: %v", err))
		return 1
	}

	// If they gave an S3 bucket make the S3 librarian, otherwise fall back
	// to the local librarian.
	var librarian snapshot.Librarian
	var librarianInfo string
	if s3Config.Bucket != "" {
		librarian, err = snapshot.NewS3Librarian(s3Config)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error creating S3 librarian: %v", err))
			return 1
		}
		librarianInfo = fmt.Sprintf("Amazon S3 -> Region: %q Bucket: %q Key Prefix: %q",
			s3Config.Region, s3Config.Bucket, s3Config.KeyPrefix)
	} else {
		localConfig.Path, err = filepath.Abs(localConfig.Path)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error parsing snapshot-path: %v", err))
			return 1
		}
		librarian, err = snapshot.NewLocalLibrarian(localConfig)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error creating local librarian: %v", err))
			return 1
		}
		librarianInfo = fmt.Sprintf("Local -> Path: %q", localConfig.Path)
	}

	// Initialize the snapshot agent.
	agent, err := snapshot.NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		c.Ui.Error(fmt.Sprintf("Error creating snapshot agent: %v", err))
		return 1
	}

	// Give a welcome message along with a aynopsis of the config.
	c.Ui.Output("Consul snapshot agent running!")
	c.Ui.Info(fmt.Sprintf("         Version: %s", c.HumanVersion))
	if *datacenter == "" {
		c.Ui.Info(fmt.Sprintf("      Datacenter: (default)"))
	} else {
		c.Ui.Info(fmt.Sprintf("      Datacenter: %q", *datacenter))
	}
	c.Ui.Info(fmt.Sprintf("        Interval: %q", agentConfig.Interval))
	c.Ui.Info(fmt.Sprintf("          Retain: %d", agentConfig.Retain))
	c.Ui.Info(fmt.Sprintf("           Stale: %v", agentConfig.AllowStale))
	if agentConfig.Interval > 0 {
		c.Ui.Info(fmt.Sprintf("            Mode: daemon"))
		c.Ui.Info(fmt.Sprintf("         Service: %q", agentConfig.Service))
		c.Ui.Info(fmt.Sprintf("Deregister After: %q", agentConfig.DeregisterAfter))
		c.Ui.Info(fmt.Sprintf("        Lock Key: %q", agentConfig.LockKey))
		c.Ui.Info(fmt.Sprintf("    Max Failures: %d", agentConfig.MaxFailures))
	} else {
		c.Ui.Info(fmt.Sprintf("            Mode: one-shot"))
	}
	c.Ui.Info(fmt.Sprintf("Snapshot Storage: %s", librarianInfo))

	// Start flushing live logs since we are about to start the agent. All
	// output after this point should go to the logger, not the UI.
	c.Ui.Info("")
	c.Ui.Output("Log data will now stream in as it occurs:\n")
	gatedWriter.Flush()

	// Wait for the shutdown signal, then notify the snapshotter and wait
	// for it to clean up.
	shutdownCh := make(chan struct{})
	go func() {
		<-c.ShutdownCh
		logger.Printf("[INFO] Shutdown triggered, waiting for agent to clean up...")
		close(shutdownCh)
	}()

	// Run the agent!
	if err := agent.Run(shutdownCh); err != nil {
		logger.Printf("[ERR] Snapshot agent error: %v", err)
		return 1
	}

	return 0
}
