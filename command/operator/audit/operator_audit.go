// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package audit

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

const synopsis = "Provides audit logging tools for Consul operators"

const help = `
Usage: consul operator audit <subcommand> [options]
  The Audit operator command is used to interact with Consul's Audit logging subsystem. The
  command can be used to calculate the audit log hash of a given string. 
`
