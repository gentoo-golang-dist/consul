//go:build consulent
// +build consulent

package list

import (
	"context"
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/partition"
	"github.com/mitchellh/cli"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.BoolVar(&c.showMeta, "show-meta", false, "Indicates that admin partition metadata such "+
		"as the raft indices should be shown for the admin partition")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	return c
}

type cmd struct {
	UI    cli.Ui
	flags *flag.FlagSet
	http  *flags.HTTPFlags

	showMeta bool
	format   string
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	partitions, _, err := client.Partitions().List(context.Background(), nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error listing partitions: %v", err))
		return 1
	}

	switch c.format {
	case "json":
		return partition.PrintJSON(partitions.Partitions, c.UI)
	default:
		partition.PrintAll(partitions, c.UI, c.showMeta)
	}
	return 0
}

func (c *cmd) Synopsis() string {
	return "List all admin partitions"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul admin-partition list [options]

  Lists all admin partitions.

  Example:

    $ consul admin-partition list

  JSON Output:

    $ consul admin-partition list -format json
`
)
