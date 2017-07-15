package command

import (
	"flag"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/configutil"
)

type OperatorAreaCreateCommand struct {
	BaseCommand
}

func (c *OperatorAreaCreateCommand) Help() string {
	helpText := `
Usage: consul operator area create [options]

Create a new network area.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaCreateCommand) Synopsis() string {
	return "Create a new network area"
}

func (c *OperatorAreaCreateCommand) Run(args []string) int {
	f := c.BaseCommand.NewFlagSet(c)

	var peerDatacenter configutil.StringValue
	var retryJoins configutil.AppendSliceValue
	var useTLS configutil.BoolValue
	f.Var(&peerDatacenter, "peer-datacenter",
		"Declares the peer Consul datacenter that will make up the other "+
			"side of this network area. Network areas always involve "+
			"a pair of datacenters: the datacenter where the area was "+
			"created, and the peer datacenter. This is required.")
	f.Var(&retryJoins, "retry-join",
		"Specifies the address of a Consul server to join to, "+
			"such as an IP or hostname with an optional port "+
			"number. This is optional and can be specified multiple "+
			"times.")
	f.Var(&useTLS, "use-tls",
		"Specifies whether gossip over this area should be encrypted with "+
			"TLS if possible.")

	if err := c.BaseCommand.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		c.UI.Error(fmt.Sprintf("Failed to parse args: %v", err))
		return 1
	}

	client, err := c.BaseCommand.HTTPClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}

	if peerDatacenter.String() == "" {
		c.UI.Error("A peer-datacenter is required to create an area.")
		return 1
	}

	area := &api.Area{
		PeerDatacenter: peerDatacenter.String(),
		RetryJoin:      []string(retryJoins),
	}
	useTLS.Merge(&area.UseTLS)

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
