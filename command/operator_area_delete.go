package command

import (
	"flag"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/configutil"
)

type OperatorAreaDeleteCommand struct {
	BaseCommand
}

func (c *OperatorAreaDeleteCommand) Help() string {
	helpText := `
Usage: consul operator area delete [options]

Remove a network area.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaDeleteCommand) Synopsis() string {
	return "Remove a network area"
}

func (c *OperatorAreaDeleteCommand) Run(args []string) int {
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

	client, err := c.BaseCommand.HTTPClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}

	operator := client.Operator()
	id, err := resolveAreaID(operator, areaID, peerDatacenter)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error deleting area: %v", err))
		return 1
	}

	if _, err := operator.AreaDelete(id, nil); err != nil {
		c.UI.Error(fmt.Sprintf("Error deleting area: %v", err))
		return 1
	}

	c.UI.Output(fmt.Sprintf("Deleted area %q!", id))
	return 0
}
