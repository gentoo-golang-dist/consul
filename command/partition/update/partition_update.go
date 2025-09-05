//go:build consulent

package update

import (
	"context"
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/partition"

	"github.com/hashicorp/consul/command/flags"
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
	c.flags.Var(&c.disableGossip, "disable-gossip", "Disable gossip for the admin partition.")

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
	showMeta      bool
	format        string
	disableGossip flags.BoolValue
}

func (c *cmd) init() {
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

	partitions := client.Partitions()
	p, _, err := partitions.Read(context.Background(), c.name, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Failed to read existing admin partition: %v", err))
		return 1
	}

	// no error but the admin partition doesn't exist - so we cannot "update" it
	if p == nil {
		c.UI.Error(fmt.Sprintf("Cannot update non-existent admin partition: %s", c.name))
		return 1
	}

	// update the description
	if c.description != "" {
		p.Description = c.description
	}

	// update the disable gossip flag if it was set
	c.disableGossip.Merge(&p.DisableGossip)

	pOut, _, err := partitions.Update(context.Background(), p, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error creating admin partition %q : %v", p.Name, err))
		return 1
	}

	if pOut != nil {
		switch c.format {
		case "json":
			return partition.PrintJSON(pOut, c.UI)
		default:
			partition.Print(pOut, c.UI, c.showMeta)
		}
	} else {
		c.UI.Warn(fmt.Sprintf("No admin partition returned by the update request for admin partition %q", p.Name))
	}

	return 0
}

func (c *cmd) Synopsis() string {
	return "Update an admin partition"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul partition update -name <admin partition name> [options]

  Request an admin partition to be update. Construction of the admin partition
  definition is handled by this command from the CLI arguments.

  Example:

    $ consul partition update -name partition1 -description "first admin partition"
`
)
