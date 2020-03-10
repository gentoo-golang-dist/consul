// +build consulent

package consul

import (
	"sort"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

// SegmentList returns a list of all network segments configured on this server.
func (op *Operator) SegmentList(args *structs.DCSpecificRequest, reply *[]string) error {
	if err := op.srv.FeatureCheck(license.FeatureNetworkSegments, false, true); err != nil {
		return err
	}
	if done, err := op.srv.forward("Operator.SegmentList", args, args, reply); done {
		return err
	}

	// Operator read access is required in order to list areas.
	rule, err := op.srv.ResolveToken(args.Token)
	if err != nil {
		return err
	}
	if rule != nil && rule.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	var segments []string
	for segment := range op.srv.LANSegments() {
		segments = append(segments, segment)
	}
	sort.Strings(segments)
	*reply = segments

	return nil
}
