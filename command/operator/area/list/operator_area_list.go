//go:build consulent
// +build consulent

package list

import (
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/consul/command/flags"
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
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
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
	areas, _, err := operator.AreaList(nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error listing areas: %v", err))
		return 1
	}

	var table []string
	for _, area := range areas {
		joins := "(none)"
		if len(area.RetryJoin) > 0 {
			joins = strings.Join(area.RetryJoin, ",")
		}
		tlsStatus := "disabled"
		if area.UseTLS {
			tlsStatus = "enabled"
		}
		table = append(table, fmt.Sprintf("%s|%s|%s|%s",
			area.ID, area.PeerDatacenter, joins, tlsStatus))
	}

	sort.Strings(table)
	table = append([]string{"Area|PeerDC|RetryJoin|TLS"}, table...)
	c.UI.Output(columnize.SimpleFormat(table))
	return 0
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const synopsis = "List network areas"
const help = `
Usage: consul operator area list [options]

List network areas.
`
