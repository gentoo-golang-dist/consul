package consul

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/consul/state"
	"github.com/hashicorp/consul/consul/structs"
	"github.com/hashicorp/consul/types"
	"github.com/hashicorp/go-memdb"
	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/go-uuid"
)

func (op *Operator) AreaApply(args *structs.AreaRequest, reply *types.AreaID) error {
	if done, err := op.srv.forward("Operator.AreaApply", args, args, reply); done {
		return err
	}

	// Operator write access is required in order to create or delete an
	// area.
	acl, err := op.srv.resolveToken(args.Token)
	if err != nil {
		return err
	}
	if acl != nil && !acl.OperatorWrite() {
		return permissionDeniedErr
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

	case structs.AreaDelete:
		// Nothing else to verify here, just do the delete (we only look
		// at the ID field for this op).

	default:
		return fmt.Errorf("unknown area operation %q", args.Op)
	}
	*reply = args.Area.ID

	// Commit the area to the state store.
	resp, err := op.srv.raftApply(structs.AreaRequestType, args)
	if err != nil {
		op.srv.logger.Printf("[ERR] consul.area: Apply failed %v", err)
		return err
	}
	if respErr, ok := resp.(error); ok {
		return respErr
	}

	return nil
}

func (op *Operator) AreaList(args *structs.DCSpecificRequest, reply *structs.IndexedAreas) error {
	if done, err := op.srv.forward("Operator.AreaList", args, args, reply); done {
		return err
	}

	// Operator read access is required in order to list areas.
	acl, err := op.srv.resolveToken(args.Token)
	if err != nil {
		return err
	}
	if acl != nil && !acl.OperatorRead() {
		return permissionDeniedErr
	}

	return op.srv.blockingQuery(
		&args.QueryOptions,
		&reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.StateStore) error {
			index, areas, err := state.AreaList(ws)
			if err != nil {
				return err
			}

			reply.Index, reply.Areas = index, areas
			return nil
		})
}

func (op *Operator) AreaGet(args *structs.AreaSpecificRequest, reply *structs.IndexedAreas) error {
	if done, err := op.srv.forward("Operator.AreaGet", args, args, reply); done {
		return err
	}

	// Operator read access is required in order to get areas.
	acl, err := op.srv.resolveToken(args.Token)
	if err != nil {
		return err
	}
	if acl != nil && !acl.OperatorRead() {
		return permissionDeniedErr
	}

	return op.srv.blockingQuery(
		&args.QueryOptions,
		&reply.QueryMeta,
		func(ws memdb.WatchSet, state *state.StateStore) error {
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

func (op *Operator) AreaMembers(args *structs.AreaSpecificRequest, reply *structs.AreaMembersResponse) error {
	if done, err := op.srv.forward("Operator.AreaMembers", args, args, reply); done {
		return err
	}

	// Operator read access is required in order to fetch an area.
	acl, err := op.srv.resolveToken(args.Token)
	if err != nil {
		return err
	}
	if acl != nil && !acl.OperatorRead() {
		return permissionDeniedErr
	}

	// Pull the area record from the state store.
	state := op.srv.fsm.State()
	_, area, err := state.AreaGet(nil, args.ID)
	if err != nil {
		return err
	}

	// Construct a basic response. This is enough to give a 404 if the
	// area doesn't exist, or an empty list of members if the area exists
	// but hasn't had Serf set up yet.
	*reply = structs.AreaMembersResponse{
		Area: area,
	}

	// Try to pull the members.
	if cluster, ok := op.srv.gossipNetwork.GetArea(area.ID); ok {
		reply.Members = structs.FormatSerfMembers(cluster)
	}
	return nil
}

func (op *Operator) AreaJoin(args *structs.AreaSpecificRequest, reply *[]*structs.AreaJoinResponse) error {
	if done, err := op.srv.forward("Operator.AreaJoin", args, args, reply); done {
		return err
	}

	// This lets us use an empty response list to indicate that the area
	// doesn't exist.
	if len(args.Join) == 0 {
		return fmt.Errorf("no addresses given to join")
	}

	// Operator write access is required in order to join an area.
	acl, err := op.srv.resolveToken(args.Token)
	if err != nil {
		return err
	}
	if acl != nil && !acl.OperatorWrite() {
		return permissionDeniedErr
	}

	// Pull the area record from the state store.
	state := op.srv.fsm.State()
	_, area, err := state.AreaGet(nil, args.ID)
	if err != nil {
		return err
	}

	// Return a nil response if the area doesn't exist.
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
	*reply = []*structs.AreaJoinResponse{}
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
		*reply = append(*reply, &structs.AreaJoinResponse{
			Address: addr,
			Joined:  n > 0,
			Error:   what,
		})
	}
	return nil
}
