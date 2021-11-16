//go:build consulent
// +build consulent

package consul

import (
	"net"
	"sort"
	"strconv"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

// SegmentAddr returns the advertise host:port for a configured network segment.
func (op *Operator) SegmentAddr(args *structs.SegmentAddrRequest, reply *string) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureNetworkSegments, false, true); err != nil {
		return err
	}

	// Usually, this is the place where calls are being forwarded.
	// This endpoint is being used to ask every individual server for its
	// network segment address and it the caller is responsible for going
	// to the right server directly.

	var addr string
	for _, segment := range op.srv.config.Segments {
		if segment.Name == args.Segment {
			addr = net.JoinHostPort(segment.Advertise, strconv.Itoa(segment.Port))
			break
		}
	}
	*reply = addr

	return nil
}

// SegmentList returns a list of all network segments configured on this server.
func (op *Operator) SegmentList(args *structs.DCSpecificRequest, reply *[]string) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureNetworkSegments, false, true); err != nil {
		return err
	}
	if done, err := op.srv.ForwardRPC("Operator.SegmentList", args, reply); done {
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
