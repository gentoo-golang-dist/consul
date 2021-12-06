//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"strings"

	"github.com/hashicorp/go-memdb"
	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/types"
)

// AreaApply updates the state store for a network area create or delete
// operation. The gossip syncer will pick up these changes and configure the
// gossip network and router to match.
func (op *Operator) AreaApply(args *structs.AreaRequest, reply *types.AreaID) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return err
	}

	if done, err := op.srv.ForwardRPC("Operator.AreaApply", args, reply); done {
		return err
	}

	// Operator write access is required in order to create or delete an
	// area.
	rule, err := op.srv.ResolveToken(args.Token)
	if err != nil {
		return err
	}
	if rule != nil && rule.OperatorWrite(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	if args.Op != structs.AreaDelete {
		if canFederate, err := op.srv.fsm.State().CanJoinDatacenters(nil); err != nil {
			return err
		} else if !canFederate {
			return fmt.Errorf("network areas cannot be manipulated while multiple admin partitions exist")
		}
	}

	switch args.Op {
	case structs.AreaCreate:
		// A peer datacenter is required in order to form a tag. We may
		// expand this to other things later, but for now all we support
		// is pairs of Consul datacenters (this DC + PeerDatacenter).
		if args.Area.PeerDatacenter == "" {
			return fmt.Errorf("peer datacenter must be set when creating a new area")
		}

		// We can't peer with ourselves.
		if args.Area.PeerDatacenter == op.srv.config.Datacenter {
			return fmt.Errorf("peer datacenter must not be %q", op.srv.config.Datacenter)
		}

		// Users can't control the ID they get - that way we can safely
		// use it for snapshot filenames, etc.
		if args.Area.ID != "" {
			return fmt.Errorf("ID must be empty when creating a new area")
		}

		// We are relying on the fact that UUIDs are random and unlikely
		// to collide since this isn't inside a write transaction.
		state := op.srv.fsm.State()
		for {
			tmpID, err := uuid.GenerateUUID()
			if err != nil {
				return fmt.Errorf("UUID generation for area failed: %v", err)
			}
			args.Area.ID = types.AreaID(tmpID)

			_, area, err := state.AreaGet(nil, args.Area.ID)
			if err != nil {
				return fmt.Errorf("area lookup failed: %v", err)
			}
			if area == nil {
				break
			}
		}

	case structs.AreaUpdate:
		// Need an ID to look up
		if args.Area.ID == "" {
			return fmt.Errorf("ID must be given when updating an area")
		}

		state := op.srv.fsm.State()
		_, area, err := state.AreaGet(nil, args.Area.ID)
		if err != nil {
			return fmt.Errorf("area lookup failed: %v", err)
		}
		if area == nil {
			return fmt.Errorf("area does not exist")
		}
		if area.PeerDatacenter != args.Area.PeerDatacenter {
			return fmt.Errorf("peer datacenter cannot be modified")
		}

	case structs.AreaDelete:
		// Nothing else to verify here, just do the delete (we only look
		// at the ID field for this op).

	default:
		return fmt.Errorf("unknown area operation %q", args.Op)
	}
	*reply = args.Area.ID

	// Commit the area to the state store.
	_, err = op.srv.raftApply(structs.AreaRequestType, args)
	if err != nil {
		return fmt.Errorf("apply failed: %w", err)
	}
	return nil
}

// AreaList returns all network areas from the state store. These may not yet
// be set up in the gossip network or router, depending on if the gossip syncer
// has run yet.
func (op *Operator) AreaList(args *structs.DCSpecificRequest, reply *structs.IndexedAreas) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return err
	}
	if done, err := op.srv.ForwardRPC("Operator.AreaList", args, reply); done {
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

	return op.srv.blockingQuery(
		&args.QueryOptions,
		&reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, areas, err := state.AreaList(ws)
			if err != nil {
				return err
			}

			reply.Index, reply.Areas = index, areas
			return nil
		})
}

// AreaGet returns a network area from the state store. This may not yet be set
// up in the gossip network or router, depending on if the gossip syncer has run
// yet.
func (op *Operator) AreaGet(args *structs.AreaSpecificRequest, reply *structs.IndexedAreas) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return err
	}
	if done, err := op.srv.ForwardRPC("Operator.AreaGet", args, reply); done {
		return err
	}

	// Operator read access is required in order to get areas.
	rule, err := op.srv.ResolveToken(args.Token)
	if err != nil {
		return err
	}
	if rule != nil && rule.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	return op.srv.blockingQuery(
		&args.QueryOptions,
		&reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.Store) error {
			index, area, err := state.AreaGet(ws, args.ID)
			if err != nil {
				return err
			}

			reply.Index = index
			if area != nil {
				reply.Areas = append(reply.Areas, area)
			}
			return nil
		})
}

// AreaMembers returns the Serf information about the servers in a network area.
func (op *Operator) AreaMembers(args *structs.AreaSpecificRequest, reply *structs.AreaMembersResponse) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return err
	}

	if done, err := op.srv.ForwardRPC("Operator.AreaMembers", args, reply); done {
		return err
	}

	// Operator read access is required in order to fetch an area.
	rule, err := op.srv.ResolveToken(args.Token)
	if err != nil {
		return err
	}
	if rule != nil && rule.OperatorRead(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	// Pull the area record from the state store.
	state := op.srv.fsm.State()
	_, area, err := state.AreaGet(nil, args.ID)
	if err != nil {
		return err
	}

	// Construct a basic response. This is enough to give a 404 if the
	// area doesn't exist.
	*reply = structs.AreaMembersResponse{
		Area: area,
	}
	if area == nil {
		return nil
	}

	// Look for a cluster and then do the join.
	cluster, ok := op.srv.gossipNetwork.GetArea(area.ID)
	if !ok {
		return fmt.Errorf("could not get members for area %q, area may not be fully started, or may no longer exist", area.ID)
	}

	reply.Members = structs.FormatSerfMembers(cluster)
	return nil
}

// AreaJoin attempts to join the given addresses into the network area. If the
// area exists in the state store but not the gossip network, then we do not
// return an error, but give a response where none of the joins worked.
func (op *Operator) AreaJoin(args *structs.AreaSpecificRequest, reply *structs.AreaJoinResponse) error {
	if err := op.srv.licenseManager.FeatureCheck(license.FeatureAdvancedFederation, false, true); err != nil {
		return err
	}
	if done, err := op.srv.ForwardRPC("Operator.AreaJoin", args, reply); done {
		return err
	}

	// This lets us use an empty response list to indicate that the area
	// doesn't exist.
	if len(args.Join) == 0 {
		return fmt.Errorf("no addresses given to join")
	}

	// Operator write access is required in order to join an area.
	rule, err := op.srv.ResolveToken(args.Token)
	if err != nil {
		return err
	}
	if rule != nil && rule.OperatorWrite(nil) != acl.Allow {
		return acl.ErrPermissionDenied
	}

	// Pull the area record from the state store.
	state := op.srv.fsm.State()
	_, area, err := state.AreaGet(nil, args.ID)
	if err != nil {
		return err
	}

	// Construct a basic response. This is enough to give a 404 if the
	// area doesn't exist.
	*reply = structs.AreaJoinResponse{
		Area: area,
	}
	if area == nil {
		return nil
	}

	// Look for a cluster and then do the join.
	cluster, ok := op.srv.gossipNetwork.GetArea(area.ID)
	if !ok {
		return fmt.Errorf("could not join area %q, area may not be fully started, or may no longer exist", area.ID)
	}

	// Join individually so we can do a nicer job with the reporting per
	// address.
	for _, addr := range args.Join {
		n, err := cluster.Join([]string{addr}, true)
		var what string
		if err != nil {
			// The error reporting here is super obtuse, so we clean
			// it up if possible.
			if merr, ok := err.(*multierror.Error); ok {
				what = merr.Errors[0].Error()
				prefix := fmt.Sprintf("Failed to join %s: ", addr)
				what = strings.TrimPrefix(what, prefix)
				if strings.Contains(what, "EOF") {
					what += ": server hung up or does not have matching area configured"
				}
			} else {
				what = err.Error()
			}
		}
		reply.Results = append(reply.Results, &structs.AreaJoinResult{
			Address: addr,
			Joined:  n > 0,
			Error:   what,
		})
	}
	return nil
}
