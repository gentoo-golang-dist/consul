//go:build consulent
// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

// GetSamenessGroupFailoverTargets retrieves a sameness group by name and partition and returns back
// the list of failover targets for querying
func (q *queryServerWrapper) GetSamenessGroupFailoverTargets(name string, entMeta acl.EnterpriseMeta) ([]structs.QueryFailoverTarget, error) {
	_, sg, err := q.sl.samenessGroupLookup(name, entMeta)
	if err != nil {
		return nil, err
	}

	if sg == nil {
		return nil, fmt.Errorf("no sameness group found matching %s", name)
	}

	return sg.ToQueryFailoverTargets(entMeta.NamespaceOrEmpty()), nil
}

func querySameness(q queryServer,
	query structs.PreparedQuery,
	args *structs.PreparedQueryExecuteRequest,
	reply *structs.PreparedQueryExecuteResponse) error {
	targets := make([]structs.QueryFailoverTarget, 0)
	if sg := query.Service.SamenessGroup; sg != "" {
		tgs, err := q.GetSamenessGroupFailoverTargets(sg, query.Service.EnterpriseMeta)
		if err != nil {
			return err
		}
		targets = append(targets, tgs...)
	}

	// Attempt the first target
	if targets != nil && len(targets) >= 1 {
		err := targetSelector(q, query, args, targets[0], reply)

		if err == nil && len(reply.Nodes) > 0 {
			return nil
		}
	}

	// Only a single target, so there are no retries available to us
	if len(targets) <= 1 {
		reply.Failovers = 0
		return nil
	}

	// If we failed for the first target, then failover to the subsequent members
	failovers := 0
	for _, target := range targets[1:] {
		// This keeps track of how many iterations we actually run.
		failovers++

		err := targetSelector(q, query, args, target, reply)
		if err != nil {
			continue
		}

		// We can stop if we found some nodes.
		if len(reply.Nodes) > 0 {
			break
		}
	}

	// Set this at the end because the response from the remote doesn't have
	// this information.
	reply.Failovers = failovers
	return nil
}

func (sl stateLookup) samenessGroupLookup(name string, entMeta acl.EnterpriseMeta) (uint64, *structs.SamenessGroupConfigEntry, error) {
	state := sl.srv.fsm.State()
	return state.GetSamenessGroup(nil, name, nil, entMeta.PartitionOrDefault())
}

func parseSameness(svc *structs.ServiceQuery) error {
	// Do not allow failover and sameness groups to be set together, the two are mutually exclusive
	if !svc.Failover.IsEmpty() && svc.SamenessGroup != "" {
		return fmt.Errorf("sameness group and service failover configurations cannot be set at the same time")
	}
	return nil
}
