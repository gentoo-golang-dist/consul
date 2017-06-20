package command

import (
	"flag"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/configutil"
	"github.com/ryanuber/columnize"
)

type OperatorAreaJoinCommand struct {
	BaseCommand
}

func (c *OperatorAreaJoinCommand) Help() string {
	helpText := `
Usage: consul operator area join [options] ADDRESSES

Join Consul servers into an existing network area by address, such as
an IP or hostname with an optional port. Multiple addresses may be given.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaJoinCommand) Synopsis() string {
	return "Join Consul servers into an existing network area"
}

func (c *OperatorAreaJoinCommand) Run(args []string) int {
	f := c.BaseCommand.NewFlagSet(c)

	var areaID configutil.StringValue
	var peerDatacenter configutil.StringValue
	f.Var(&areaID, "id",
		"Looks up the area to operate on by its ID. This "+
			"can be given instead of a peer datacenter.")
	f.Var(&peerDatacenter, "peer-datacenter",
		"Looks up the area to operate on by its peer datacenter. This "+
			"can be given instead of an ID.")

	if err := c.BaseCommand.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		c.UI.Error(fmt.Sprintf("Failed to parse args: %v", err))
		return 1
	}

	addresses := f.Args()
	if len(addresses) == 0 {
		c.UI.Error("At least one address is required to join")
		return 1
	}

	client, err := c.BaseCommand.HTTPClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}

	operator := client.Operator()
	id, err := resolveAreaID(operator, areaID, peerDatacenter)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error joining area: %v", err))
		return 1
	}

	resp, _, err := operator.AreaJoin(id, []string(addresses), nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error joining area: %v", err))
		return 1
	}

	var joined int
	table := []string{"Address|Joined|Error"}
	for _, entry := range resp {
		if entry.Joined {
			joined++
		}
		what := "(none)"
		if entry.Error != "" {
			what = entry.Error
		}
		table = append(table, fmt.Sprintf("%s|%v|%s", entry.Address, entry.Joined, what))
	}
	c.UI.Output(columnize.SimpleFormat(table))

	if joined == 0 {
		return 1
	} else {
		return 0
	}
}
