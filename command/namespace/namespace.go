//go:build consulent
// +build consulent

package namespace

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

const synopsis = "Interact with Consul Enterprise Namespaces"
const help = `
Usage: consul namespace <subcommand> [options] [args]

  This command has subcommands for interacting with Consul Enterprise
  Namespaces. Here are some simple examples. More detailed
  examples are available in the subcommands or the documentation.

  Create a Namespace
  
    $ consul namespace create -name team1
  
  Create or Update a Namespace from its full definition:

    $ consul namespace write ns1.hcl

  Read a Namespace:

    $ consul namespace read ns1

  List all Namespaces:

    $ consul namespace list
    
  Update a namespace
    
    $ consul namespace update -name team1 -description "first namespace"

  Delete a Namespace:

    $ consul namespace delete ns1

  For more examples, ask for subcommand help or view the documentation.
`
