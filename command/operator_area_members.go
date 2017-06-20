package command

import (
	"flag"
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/configutil"
	"github.com/ryanuber/columnize"
)

type OperatorAreaMembersCommand struct {
	BaseCommand
}

func (c *OperatorAreaMembersCommand) Help() string {
	helpText := `
Usage: consul operator area members [options]

Display Consul server members present in a network area, or all areas if
no area is specified.

` + c.BaseCommand.Help()

	return strings.TrimSpace(helpText)
}

func (c *OperatorAreaMembersCommand) Synopsis() string {
	return "Display Consul server members present in network areas"
}

func (c *OperatorAreaMembersCommand) Run(args []string) int {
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

	type result struct {
		areaID string
		member *api.SerfMember
	}

	var results []result
	operator := client.Operator()
	if areaID.String() != "" || peerDatacenter.String() != "" {
		id, err := resolveAreaID(operator, areaID, peerDatacenter)
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error listing area: %v", err))
			return 1
		}

		members, _, err := operator.AreaMembers(id, nil)
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error listing area %q: %v", id, err))
			return 1
		}
		for _, member := range members {
			results = append(results, result{id, member})
		}
	} else {
		areas, _, err := operator.AreaList(nil)
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error listing areas: %v", err))
			return 1
		}

		for _, area := range areas {
			members, _, err := operator.AreaMembers(area.ID, nil)
			if err != nil {
				c.UI.Error(fmt.Sprintf("Error listing area %q: %v", area.ID, err))
				return 1
			}
			for _, member := range members {
				results = append(results, result{area.ID, member})
			}
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].areaID < results[j].areaID {
			return true
		} else if results[i].areaID > results[j].areaID {
			return false
		} else if results[i].member.Datacenter < results[j].member.Datacenter {
			return true
		} else if results[i].member.Datacenter > results[j].member.Datacenter {
			return false
		} else {
			return results[i].member.Name < results[j].member.Name
		}
	})

	table := []string{"Area|Node|Address|Status|Build|Protocol|DC|RTT"}
	for _, r := range results {
		addr := net.TCPAddr{IP: r.member.Addr, Port: int(r.member.Port)}
		rtt := "(unknown)"
		if r.member.RTT >= 0 {
			rtt = r.member.RTT.String()
		}
		table = append(table, fmt.Sprintf("%s|%s|%s|%s|%s|%d|%s|%s",
			r.areaID, r.member.Name, addr.String(), r.member.Status,
			r.member.Build, r.member.Protocol, r.member.Datacenter, rtt))
	}
	c.UI.Output(columnize.SimpleFormat(table))
	return 0
}
