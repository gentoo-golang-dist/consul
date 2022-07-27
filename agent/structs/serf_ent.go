//go:build consulent
// +build consulent

package structs

import (
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/serf/serf"
)

// SerfMember is used to represent a Serf member outside of Consul. This lets us
// elide the internal details of the member structure, and convert the status
// into something more friendly.
type SerfMember struct {
	ID         string
	Name       string
	Addr       net.IP
	Port       uint16
	Datacenter string
	Role       string
	Build      string
	Protocol   int
	Status     string
	RTT        time.Duration // Set to -1 seconds if not available.
}

type SerfMembers []SerfMember

func FormatSerfMembers(cluster *serf.Serf) []SerfMember {
	// The calculations will safely handle the nil if there is no coordinate
	// available.
	self := cluster.LocalMember()
	coord, _ := cluster.GetCoordinate()

	raw := cluster.Members()
	members := make(SerfMembers, len(raw))
	for i, member := range raw {
		// This logic matches the "consul members" command.
		build := member.Tags["build"]
		if build == "" {
			build = "< 0.3"
		} else if idx := strings.Index(build, ":"); idx != -1 {
			build = build[:idx]
		}

		// This ignores errors and just shows 0 if the protocol can't be
		// parsed.
		protocol, _ := strconv.Atoi(member.Tags["vsn"])

		// This logic matches the "consul members" command.
		var role string
		switch member.Tags["role"] {
		case "node":
			role = "client"
		case "consul":
			role = "server"
		default:
			role = "unknown"
		}

		// Compute the RTT, or give a sentinel if it's not available. We
		// always set our local member's RTT to exactly zero.
		rtt := -1 * time.Second
		if member.Name == self.Name {
			rtt = 0
		} else {
			other, ok := cluster.GetCachedCoordinate(member.Name)
			if coord != nil && ok {
				rtt = coord.DistanceTo(other)
			}
		}

		members[i] = SerfMember{
			ID:         member.Tags["id"],
			Name:       member.Name,
			Addr:       member.Addr,
			Port:       member.Port,
			Datacenter: member.Tags["dc"],
			Role:       role,
			Build:      build,
			Protocol:   protocol,
			Status:     member.Status.String(),
			RTT:        rtt,
		}
	}
	return members
}
