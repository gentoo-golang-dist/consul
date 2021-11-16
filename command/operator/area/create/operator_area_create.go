//go:build consulent
// +build consulent

package create

import (
	"flag"
	"fmt"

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

	// flags
	peerDatacenter flags.StringValue
	retryJoins     flags.AppendSliceValue
	useTLS         flags.BoolValue
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.Var(&c.peerDatacenter, "peer-datacenter",
		"Declares the peer Consul datacenter that will make up the other "+
			"side of this network area. Network areas always involve "+
			"a pair of datacenters: the datacenter where the area was "+
			"created, and the peer datacenter. This is required.")
	c.flags.Var(&c.retryJoins, "retry-join",
		"Specifies the address of a Consul server to join to, "+
			"such as an IP or hostname with an optional port "+
			"number. This is optional and can be specified multiple "+
			"times.")
	c.flags.Var(&c.useTLS, "use-tls",
		"Specifies whether gossip over this area should be encrypted with "+
			"TLS if possible.")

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

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}

	if c.peerDatacenter.String() == "" {
		c.UI.Error("A peer-datacenter is required to create an area.")
		return 1
	}

	area := &api.Area{
		PeerDatacenter: c.peerDatacenter.String(),
		RetryJoin:      []string(c.retryJoins),
	}
	c.useTLS.Merge(&area.UseTLS)

	operator := client.Operator()
	areaID, _, err := operator.AreaCreate(area, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error creating area: %v", err))
		return 1
	}

	c.UI.Output(fmt.Sprintf("Created area %q with peer datacenter %q!",
		areaID, area.PeerDatacenter))
	return 0
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const synopsis = "Create a new network area"
const help = `
Usage: consul operator area create [options]

  Create a new network area.
`
