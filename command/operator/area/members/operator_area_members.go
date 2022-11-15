//go:build consulent
// +build consulent

package members

import (
	"flag"
	"fmt"
	"net"
	"sort"

	"github.com/hashicorp/consul/api"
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

	client, err := c.http.APIClient()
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
	if c.areaID.String() != "" || c.peerDatacenter.String() != "" {
		id, err := resolve.AreaID(operator, c.areaID.String(), c.peerDatacenter.String())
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

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const synopsis = "Display Consul server members present in network areas"
const help = `
Usage: consul operator area members [options]

Display Consul server members present in a network area, or all areas if
no area is specified.
`
