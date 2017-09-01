// +build ent

package command

import (
	"fmt"

	consulapi "github.com/hashicorp/consul/api"
)

// getSegmentMembers returns a list of client member nodes in non-default segments.
func getSegmentMembers(client *consulapi.Client) ([]*consulapi.AgentMember, error) {
	var members []*consulapi.AgentMember

	segments, _, err := client.Operator().SegmentList(nil)
	if err != nil {
		return nil, fmt.Errorf("Error retrieving segment list: %s", err)
	}

	for _, segment := range segments {
		segmentMembers, err := client.Agent().MembersOpts(consulapi.MembersOpts{Segment: segment})
		if err != nil {
			return nil, fmt.Errorf("Error retrieving segment list: %s", err)
		}
		for _, m := range segmentMembers {
			// Only add servers from the default segment to avoid duplicates
			if m.Tags["role"] == "consul" && segment == "" {
				members = append(members, m)
			} else if m.Tags["role"] == "node" {
				members = append(members, m)
			}
		}
	}

	return members, nil
}
