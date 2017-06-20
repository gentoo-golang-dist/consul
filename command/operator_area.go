package command

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/configutil"
	"github.com/mitchellh/cli"
)

type OperatorAreaCommand struct {
	BaseCommand
}

func (c *OperatorAreaCommand) Help() string {
	helpText := `
Usage: consul operator area <subcommand> [options]

The area operator command is used to interact with Consul's network area
subsystem. Network areas are used to link together Consul servers in different
Consul datacenters. With network areas, Consul datacenters can be linked
together in ways other than a fully-connected mesh, as is required for Consul's
WAN.

`

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaCommand) Synopsis() string {
	return "Provides tools for working with network areas"
}

func (c *OperatorAreaCommand) Run(args []string) int {
	return cli.RunResultHelp
}

func resolveAreaID(operator *api.Operator, areaID configutil.StringValue,
	peerDatacenter configutil.StringValue) (string, error) {

	id, dc := areaID.String(), peerDatacenter.String()
	if id != "" && dc != "" {
		return "", fmt.Errorf("cannot specify both -id and -peer-datacenter")
	}
	if id == "" && dc == "" {
		return "", fmt.Errorf("must specify either -id or -peer-datacenter")
	}

	if id != "" {
		return id, nil
	}

	areas, _, err := operator.AreaList(nil)
	if err != nil {
		return "", fmt.Errorf("could not look up area for peer datacenter %q: %v", dc, err)
	}

	for _, area := range areas {
		if area.PeerDatacenter == dc {
			return area.ID, nil
		}
	}

	return "", fmt.Errorf("could not find area for peer datacenter %q", dc)
}
