//go:build consulent
// +build consulent

package update

import (
	"flag"
	"fmt"

	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/operator/area/resolve"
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
	areaID         flags.StringValue
	peerDatacenter flags.StringValue
	useTLS         flags.BoolValue
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.flags.Var(&c.areaID, "id",
		"Looks up the area to operate on by its ID. This "+
			"can be given instead of a peer datacenter.")
	c.flags.Var(&c.peerDatacenter, "peer-datacenter",
		"Looks up the area to operate on by its peer datacenter. This "+
			"can be given instead of an ID.")
	c.flags.Var(&c.useTLS, "use-tls",
		"Specifies whether gossip over this area should be encrypted with "+
			"TLS if possible. Must be one of `true|false`.")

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

	operator := client.Operator()
	if c.areaID.String() == "" && c.peerDatacenter.String() == "" {
		c.UI.Error("Must provide either an area ID or a peer datacenter to be updated.")
		return 1
	}
	id, err := resolve.AreaID(operator, c.areaID.String(), c.peerDatacenter.String())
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
	c.useTLS.Merge(&area.UseTLS)

	_, _, err = operator.AreaUpdate(area.ID, area, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error updating area: %v", err))
		return 1
	}

	c.UI.Output(fmt.Sprintf("Updated area %q", id))
	return 0
}
func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const synopsis = "Update the configuration of a network area"
const help = `
Usage: consul operator area update [options]

Create a new network area.
`
