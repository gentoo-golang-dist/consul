//go:build consulent

package create

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/partition"
	"github.com/mitchellh/cli"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.http = &flags.HTTPFlags{}
	c.flags.BoolVar(&c.showMeta, "show-meta", false, "Indicates that admin partition metadata such "+
		"as the raft indices should be shown for the admin partition")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	c.flags.StringVar(&c.name, "name", "", "The admin partition name. This flag is required.")
	c.flags.StringVar(&c.description, "description", "", "A description of the admin partition.")
	c.flags.BoolVar(&c.disableGossip, "disable-gossip", false, "Disable gossip for the admin partition.")

	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	return c
}

type cmd struct {
	UI    cli.Ui
	flags *flag.FlagSet
	http  *flags.HTTPFlags

	name          string
	description   string
	token         string
	disableGossip bool

	format    string
	testStdin io.Reader
	showMeta  bool
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	if len(c.flags.Args()) > 0 {
		c.UI.Error("Too many arguments provided, expected 0")
		return 1
	}

	if c.name == "" {
		c.UI.Error("The -name option is required for specifying the admin partition name to create")
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	// create the basic admin partition
	part := api.Partition{
		Name:          c.name,
		Description:   c.description,
		DisableGossip: c.disableGossip,
	}

	p := client.Partitions()

	partitionOut, _, err := p.Create(context.Background(), &part, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error creating admin partition %q : %v", part.Name, err))
		return 1
	}

	if partitionOut != nil {
		switch c.format {
		case "json":
			return partition.PrintJSON(partitionOut, c.UI)
		default:
			partition.Print(partitionOut, c.UI, c.showMeta)
		}
	} else {
		c.UI.Warn(fmt.Sprintf("No admin partition returned by the create request for admin partition %q", part.Name))
	}

	return 0
}

func (c *cmd) Synopsis() string {
	return "Create an admin partition"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul partition create -name <admin partition name> [options]

  Request an admin partition to be created. Construction of the admin partition
  definition is handled by this command from the CLI arguments.

  Example:

    $ consul partition create -name partition1 -description "first admin partition"
`
)
