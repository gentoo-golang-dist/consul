//go:build consulent
// +build consulent

package license

import (
	"github.com/hashicorp/consul/command/flags"
	"github.com/mitchellh/cli"
)

func New() *cmd {
	return &cmd{}
}

type cmd struct{}

func (c *cmd) Run(args []string) int {
	return cli.RunResultHelp
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, nil)
}

const synopsis = "Interact with Consul Enterprise licensing"
const help = `
Usage: consul license <subcommand> [options] [args]

  This command has subcommands for interacting with Consul Enterprise licensing
  Here are some simple examples, and more detailed examples are
  available in the subcommands or the documentation.

  Retrieve the current license:

      $ consul license get
		
  Inspect a binary license:

      $ consul license inspect

  For more examples, ask for subcommand help or view the documentation.
`
