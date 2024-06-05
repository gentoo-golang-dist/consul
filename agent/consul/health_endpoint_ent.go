//go:build consulent

package consul

import (
	"github.com/hashicorp/go-memdb"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

var (
	ErrSamenessGroupMustBeDefaultForFailover = structs.ErrSamenessGroupMustBeDefaultForFailover
	ErrSamenessGroupNotFound                 = structs.ErrSamenessGroupNotFound
)

// getArgsForSamenessGroupMembers returns the arguments for the sameness group members if SamenessGroup
// field is set in the ServiceSpecificRequest. It returns the index of the sameness group, the arguments
// for the sameness group members and an error if any.
// If SamenessGroup is not set, it returns:
// - the index 0
// - an array containing the original arguments
// - nil error
// If SamenessGroup is set on CE, it returns::
// - the index of 0
// - nil array
// - an error indicating that sameness groups are not supported in consul CE
// If SamenessGroup is set on ENT, it returns:
// - the index of the sameness group
// - an array containing the arguments for the sameness group members
// - nil error
func (h *Health) getArgsForSamenessGroupMembers(args *structs.ServiceSpecificRequest,
	ws memdb.WatchSet, state *state.Store) (uint64, []*structs.ServiceSpecificRequest, error) {
	if args.SamenessGroup == "" {
		return 0, []*structs.ServiceSpecificRequest{args}, nil
	}

	sgArgs := []*structs.ServiceSpecificRequest{}

	sgIdx, sg, err := state.GetSamenessGroup(ws, args.SamenessGroup, nil, args.Partition)
	if err != nil {
		return sgIdx, sgArgs, err
	}

	if sg == nil {
		return 0, nil, ErrSamenessGroupNotFound
	}

	if !sg.DefaultForFailover {
		return 0, nil, ErrSamenessGroupMustBeDefaultForFailover

	}

	for _, sgm := range sg.AllMembers() {
		sgArg := args.DeepCopy()
		sgArg.HealthFilterType = structs.HealthFilterExcludeCritical

		if sgm.Peer != "" {
			sgArg.PeerName = sgm.Peer
		}

		// If we are looking for a partition member, add that as the ap
		// otherwise use the provided ap
		if sgm.Partition != "" {
			sgArg.EnterpriseMeta.Partition = sgm.Partition
		}

		// Only one of dc or peer can be used.
		if sgArg.PeerName == "" && sgArg.Datacenter == "" {
			sgArg.Datacenter = h.srv.config.Datacenter
		}

		sgArgs = append(sgArgs, sgArg)
	}

	return sgIdx, sgArgs, nil
}
