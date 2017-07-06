package command

import (
	"flag"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/configutil"
)

type OperatorAreaUpdateCommand struct {
	BaseCommand
}

func (c *OperatorAreaUpdateCommand) Help() string {
	helpText := `
Usage: consul operator area update [options]

Create a new network area.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaUpdateCommand) Synopsis() string {
	return "Update the configuration of a network area"
}

func (c *OperatorAreaUpdateCommand) Run(args []string) int {
	f := c.BaseCommand.NewFlagSet(c)

	var areaID configutil.StringValue
	var peerDatacenter configutil.StringValue
	var retryJoins configutil.AppendSliceValue
	var useTLS configutil.BoolValue
	f.Var(&areaID, "id",
		"Looks up the area to operate on by its ID. This "+
			"can be given instead of a peer datacenter.")
	f.Var(&peerDatacenter, "peer-datacenter",
		"Looks up the area to operate on by its peer datacenter. This "+
			"can be given instead of an ID.")
	f.Var(&retryJoins, "retry-join",
		"Specifies the address of a Consul server to join to, "+
			"such as an IP or hostname with an optional port "+
			"number. This is optional and can be specified multiple "+
			"times.")
	f.Var(&useTLS, "use-tls",
		"Specifies whether gossip over this area should be encrypted with "+
			"TLS if possible. Must be one of `true|false`.")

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

	operator := client.Operator()
	if areaID.String() == "" && peerDatacenter.String() == "" {
		c.UI.Error("Must provide either an area ID or a peer datacenter to be updated.")
		return 1
	}
	id, err := resolveAreaID(operator, areaID, peerDatacenter)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error resolving area ID: %v", err))
		return 1
	}

	resp, _, err := operator.AreaGet(id, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error looking up area: %v", err))
		return 1
	}
	area := resp[0]
	useTLS.Merge(&area.UseTLS)
	if len(retryJoins) > 0 {
		area.RetryJoin = []string(retryJoins)
	}

	_, _, err = operator.AreaUpdate(area.ID, area, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error updating area: %v", err))
		return 1
	}

	c.UI.Output(fmt.Sprintf("Updated area %q", id))
	return 0
}
