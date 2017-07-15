package command

import (
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/ryanuber/columnize"
)

type OperatorAreaListCommand struct {
	BaseCommand
}

func (c *OperatorAreaListCommand) Help() string {
	helpText := `
Usage: consul operator area list [options]

List network areas.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaListCommand) Synopsis() string {
	return "List network areas"
}

func (c *OperatorAreaListCommand) Run(args []string) int {
	c.BaseCommand.NewFlagSet(c)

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
