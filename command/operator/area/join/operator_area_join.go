//go:build consulent
// +build consulent

package join

import (
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/operator/area/resolve"
	"github.com/mitchellh/cli"
	"github.com/ryanuber/columnize"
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
	areaID         flags.StringValue
	peerDatacenter flags.StringValue
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.Var(&c.areaID, "id",
		"Looks up the area to operate on by its ID. This "+
			"can be given instead of a peer datacenter.")
	c.flags.Var(&c.peerDatacenter, "peer-datacenter",
		"Looks up the area to operate on by its peer datacenter. This "+
			"can be given instead of an ID.")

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

	addresses := c.flags.Args()
	if len(addresses) == 0 {
		c.UI.Error("At least one address is required to join")
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
		return 1
	}

	operator := client.Operator()
	id, err := resolve.AreaID(operator, c.areaID.String(), c.peerDatacenter.String())
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error joining area: %v", err))
		return 1
	}

	resp, _, err := operator.AreaJoin(id, addresses, nil)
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

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const synopsis = "Join Consul servers into an existing network area"
const help = `
Usage: consul operator area join [options] ADDRESSES

Join Consul servers into an existing network area by address, such as
an IP or hostname with an optional port. Multiple addresses may be given.
`
