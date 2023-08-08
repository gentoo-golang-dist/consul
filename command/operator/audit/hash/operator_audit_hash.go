// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package hash

import (
	"flag"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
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

	input       string
	hashToMatch string
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.StringVar(&c.input, "input", "", "Specifies the input string to hash. This flag is required.")
	c.flags.StringVar(&c.hashToMatch, "hash-to-match", "",
		"Optional. If specified, the command outputs whether this value matches the computed hash of the 'input' value."+
			" Should be in the format: hmac_sha256:xxxx")

	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	c.help = flags.Usage(help, c.flags)
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		c.UI.Error(fmt.Sprintf("Failed to parse args: %v", err))
		return 1
	}

	// Set up a client.
	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}
	op := client.Operator()

	if c.input == "" {
		c.UI.Error("Must provide input value")
		return 1
	}

	if h := c.hashToMatch; h != "" && !strings.HasPrefix(h, "hmac_sha256:") {
		c.UI.Error("Must provide valid audit hmac hash. Prefix: `hmac_sha256:` must be included")
		return 1
	}

	opts := &api.QueryOptions{}
	req := &api.AuditHashRequest{Input: c.input}

	resp, err := op.AuditHash(req, opts)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error generating audit hash: %v", err))
		return 1
	}

	if c.hashToMatch == "" {
		c.UI.Output(resp.Hash)
		return 0
	}

	output := "No match"
	if m := resp.Hash == c.hashToMatch; m {
		output = "Match"
	}

	c.UI.Output(output)
	return 0
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return c.help
}

const synopsis = "Computes the audit hash of a string"
const help = `
Usage: consul operator audit hash -input INPUT [options]
  Computes the audit hash of a string. Can optionally compare the computed hash to a specified hash.

  Display audit hash of provided value:
    
    $ consul operator audit hash -input="my-value"

  Compare audit hash of provided value:

   $ consul operator audit hash -input="my-value" -hash-to-match="hmac_sha256:37ed9ed..."
`
