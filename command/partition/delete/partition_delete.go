//go:build consulent
// +build consulent

package delete

import (
	"context"
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/flags"
	"github.com/mitchellh/cli"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	return c
}

type cmd struct {
	UI    cli.Ui
	flags *flag.FlagSet
	http  *flags.HTTPFlags
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	args = c.flags.Args()
	if len(args) != 1 {
		c.UI.Error("Must provide exactly one positional argument to specify the name of the admin partition to delete")
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	_, err = client.Partitions().Delete(context.Background(), args[0], nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error deleting admin partition %q: %v", args[0], err))
		return 1
	}
	return 0
}

func (c *cmd) Synopsis() string {
	return "Delete an admin partition"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul admin-partition delete [options] <admin partition name>

  Delete the admin partition specified by the given name.

  Example:

    $ consul admin-partition delete ns1
`
)
