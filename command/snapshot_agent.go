package command

import (
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/logger"
	"github.com/hashicorp/consul/snapshot"
	"github.com/mitchellh/cli"
)

// SnapshotAgentCommand is a Command implementation that is used to run a
// long-running process that takes periodic snapshots of a cluster and
// optionally pushes them to offsite storage.
type SnapshotAgentCommand struct {
	ShutdownCh <-chan struct{}
	Ui         cli.Ui
}

func (c *SnapshotAgentCommand) Help() string {
	helpText := `
Usage: consul snapshot agent [options]

  Starts a long-running process that takes periodic snapshots of the state of
  the Consul servers and optionally pushes them to offsite storage.

  If ACLs are enabled, a management token must be supplied in order to perform
  snapshot operations.

  For a full list of options and examples, please see the Consul documentation.

` + apiOptsText

	return strings.TrimSpace(helpText)
}

func (c *SnapshotAgentCommand) Run(args []string) int {
	cmdFlags := flag.NewFlagSet("get", flag.ContinueOnError)
	cmdFlags.Usage = func() { c.Ui.Output(c.Help()) }

	// Consul client flags.
	httpAddr := HTTPAddrFlag(cmdFlags)
	datacenter := cmdFlags.String("datacenter", "", "")
	token := cmdFlags.String("token", "", "")

	// Logging flags.
	loggerConfig := &logger.Config{}
	cmdFlags.StringVar(&loggerConfig.LogLevel, "log-level", "INFO", "")
	cmdFlags.BoolVar(&loggerConfig.EnableSyslog, "syslog", false, "")
	cmdFlags.StringVar(&loggerConfig.SyslogFacility, "syslog-facility", "LOCAL0", "")

	// Snapshot agent flags.
	agentConfig := &snapshot.AgentConfig{}
	cmdFlags.DurationVar(&agentConfig.Interval, "interval", time.Hour, "")
	cmdFlags.IntVar(&agentConfig.Retain, "retain", 30, "")
	cmdFlags.BoolVar(&agentConfig.AllowStale, "stale", false, "")
	cmdFlags.StringVar(&agentConfig.Service, "service", "consul-snapshot", "")
	cmdFlags.DurationVar(&agentConfig.DeregisterAfter, "deregister-after", 72*time.Hour, "")
	cmdFlags.StringVar(&agentConfig.LockKey, "lock-key", "consul-snapshot/lock", "")
	cmdFlags.IntVar(&agentConfig.MaxFailures, "max-failures", 3, "")

	// Local librarian flags.
	var snapshotPath string
	cmdFlags.StringVar(&snapshotPath, "local-snapshot-path", ".", "")

	// S3 librarian flags.
	var s3Config snapshot.S3LibrarianConfig
	cmdFlags.StringVar(&s3Config.AccessKeyID, "aws-access-key-id", "", "")
	cmdFlags.StringVar(&s3Config.SecretAccessKey, "aws-secret-access-key", "", "")
	cmdFlags.StringVar(&s3Config.Region, "aws-s3-region", "", "")
	cmdFlags.StringVar(&s3Config.Bucket, "aws-s3-bucket", "", "")
	cmdFlags.StringVar(&s3Config.KeyPrefix, "aws-s3-key-prefix", "consul-snapshot", "")

	if err := cmdFlags.Parse(args); err != nil {
		return 1
	}

	// Create the logger.
	_, gatedWriter, _, logOutput, ok := logger.Setup(loggerConfig, c.Ui)
	if !ok {
		return 1
	}
	logger := log.New(logOutput, "", log.LstdFlags)

	// Create the HTTP client.
	apiConfig := api.DefaultConfig()
	apiConfig.Address = *httpAddr
	apiConfig.Datacenter = *datacenter
	apiConfig.Token = *token
	client, err := api.NewClient(apiConfig)
	if err != nil {
		c.Ui.Error(fmt.Sprintf("Error connecting to Consul agent: %v", err))
		return 1
	}

	// If they gave an S3 bucket make the S3 librarian, otherwise fall back
	// to the local librarian.
	var librarian snapshot.Librarian
	if s3Config.Bucket != "" {
		librarian, err = snapshot.NewS3Librarian(&s3Config)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error creating S3 librarian: %v", err))
			return 1
		}
	} else {
		snapshotPath, err = filepath.Abs(snapshotPath)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error parsing snapshot-path: %v", err))
			return 1
		}
		librarian, err = snapshot.NewLocalLibrarian(snapshotPath)
		if err != nil {
			c.Ui.Error(fmt.Sprintf("Error creating local librarian: %v", err))
			return 1
		}
		logger.Printf("[INFO] Storing snapshots at %q", snapshotPath)
	}

	// Initialize the snapshot agent.
	agent, err := snapshot.NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		c.Ui.Error(fmt.Sprintf("Error creating snapshot agent: %v", err))
		return 1
	}

	// Start flushing live logs since we are about to start the agent. All
	// output after this point should go to the logger, not the UI.
	gatedWriter.Flush()

	// Wait for the shutdown signal, then notify the snapshotter and wait
	// for it to clean up.
	shutdownCh := make(chan struct{})
	go func() {
		<-c.ShutdownCh
		logger.Printf("[INFO] Shutdown triggered, waiting for agent to clean up...")
		close(shutdownCh)
	}()

	// Run the agent in blocking mode, or one-shot, depending on the
	// interval.
	if agentConfig.Interval > 0 {
		if err := agent.Run(shutdownCh); err != nil {
			logger.Printf("[ERR] Snapshot agent error: %v", err)
			return 1
		}
		logger.Printf("[INFO] Snapshot agent shutdown")
	} else {
		if err := agent.RunOnce(); err != nil {
			logger.Printf("[ERR] Snapshot error: %v", err)
			return 1
		}
	}

	return 0
}

func (c *SnapshotAgentCommand) Synopsis() string {
	return "Periodically saves snapshots of Consul server state"
}
