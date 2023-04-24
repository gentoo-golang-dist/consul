//go:build consulent
// +build consulent

package list

import (
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/namespace"
	"github.com/mitchellh/cli"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.init()
	return c
}

type cmd struct {
	UI       cli.Ui
	flags    *flag.FlagSet
	http     *flags.HTTPFlags
	help     string
	showMeta bool
	format   string
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.BoolVar(&c.showMeta, "meta", false, "Indicates that namespace metadata such "+
		"as the raft indices should be shown for the namespace")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	c.http.AddPartitionFlag(c.flags)
	c.help = flags.Usage(help, c.flags)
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

	namespaces, _, err := client.Namespaces().List(nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error listing namespaces: %v", err))
		return 1
	}

	switch c.format {
	case "json":
		return namespace.PrintJSON(namespaces, c.UI)
	default:
		namespace.PrintAll(namespaces, c.UI, c.showMeta)
	}
	return 0
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(c.help, nil)
}

const (
	synopsis = "List all Namespaces"
	help     = `
Usage: consul namespace list [options]

  Lists all namespaces.

  Example:

    $ consul namespace list

  JSON Output:

    $ consul namespace list -format json
`
)
