//go:build consulent
// +build consulent

package read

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
	c.flags.BoolVar(&c.showMeta, "meta", false, "Indicates that admin partition metadata such "+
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

	args = c.flags.Args()
	if len(args) != 1 {
		c.UI.Error("Must provide exactly one positional argument to specify the name of the admin partition to read")
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	p, _, err := client.Partitions().Read(context.Background(), args[0], nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error reading admin partition %q: %v", args[0], err))
		return 1
	}

	if p == nil {
		c.UI.Error(fmt.Sprintf("admin partition %q does not exist", args[0]))
		return 1
	}

	switch c.format {
	case "json":
		return partition.PrintJSON(p, c.UI)
	default:
		partition.Print(p, c.UI, c.showMeta)
	}
	return 0
}

func (c *cmd) Synopsis() string {
	return "Read an admin partition"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul admin-partition read [options] <admin partition name>

  Reads the admin partition specified by the given name and output it.

  Example:

    $ consul admin-partition read partition1

  JSON Output:

    $ consul admin-partition read -format json partition1
`
)
