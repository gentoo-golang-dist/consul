//go:build consulent
// +build consulent

package partition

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

const synopsis = "Interact with Consul Enterprise admin partitions"
const help = `
Usage: consul admin-partition <subcommand> [options] [args]

  This command has subcommands for interacting with Consul Enterprise
  admin partitions. Here are some simple examples. More detailed
  examples are available in the subcommands or the documentation.

  Create an admin partition
  
    $ consul admin-partition create -name team1
  
  Create or Update an admin partition from its full definition:

    $ consul admin-partition write part1

  Read an admin partition:

    $ consul admin-partition read ns1

  List all admin partitions:

    $ consul admin-partition list
    
  Update an admin partition
    
    $ consul admin-partition update -name team1 -description "first admin-partition"

  Delete an admin partition:

    $ consul admin-partition delete ns1

  For more examples, ask for subcommand help or view the documentation.
`
