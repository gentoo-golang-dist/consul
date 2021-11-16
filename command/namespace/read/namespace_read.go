//go:build consulent
// +build consulent

package read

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
	UI    cli.Ui
	flags *flag.FlagSet
	http  *flags.HTTPFlags
	help  string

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

	args = c.flags.Args()
	if len(args) != 1 {
		c.UI.Error("Must provide exactly one positional argument to specify the name of the namespace to read")
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	ns, _, err := client.Namespaces().Read(args[0], nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error reading namespace %q: %v", args[0], err))
		return 1
	}

	if ns == nil {
		c.UI.Error(fmt.Sprintf("Namespace %q does not exist", args[0]))
		return 1
	}

	switch c.format {
	case "json":
		return namespace.PrintJSON(ns, c.UI)
	default:
		namespace.Print(ns, c.UI, c.showMeta)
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
	synopsis = "Read a Namespace"
	help     = `
Usage: consul namespace read [options] <namespace name>

  Reads the namespace specified by the given name and output it.

  Example:

    $ consul namespace read ns1

  JSON Output:

    $ consul namespace read -format json ns1
`
)
