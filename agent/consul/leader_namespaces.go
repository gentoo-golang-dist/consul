// +build consulent

package consul

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/consul/agent/agentpb"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-version"
)

const (
	// namespaceBatchWriteSize is the number of deletions to send in a single
	// batch operation.
	namespaceBatchWriteSize         = 128
	namespaceReplicationRoutineName = "namespace replication"
)

var (
	// TODO (namespaces) change this to 1.7.0 later on. If we do it now
	// then we wont be able to actually use namespaces. We should really
	// change how we set versions to have the authoritative value in
	// version.go and not linked in from the output of git describe.
	minNamespaceVersion = version.Must(version.NewVersion("1.6.1"))
)

func (s *Server) initLeaderNamespaces() error {
	// we only inject Namespaces in the primary datacenter
	if s.config.PrimaryDatacenter != s.config.Datacenter {
		return nil
	}

	if !ServersMeetMinimumVersion(s.LANMembers(), minNamespaceVersion) {
		s.logger.Printf("[WARN] consul: not initializing the %q namespace - server versions not new enough", agentpb.NamespaceDefaultName)
		return nil
	}

	_, ns, err := s.fsm.State().NamespaceRead(nil, agentpb.NamespaceDefaultName)
	if err != nil {
		return fmt.Errorf("failed to lookup the builtin %q namespace: %v", agentpb.NamespaceDefaultName, err)
	}

	// abort without error if the namespace already exists
	if ns != nil {
		return nil
	}

	req := agentpb.NamespaceRaftWriteRequest{
		Namespaces: []*agentpb.Namespace{
			&agentpb.Namespace{
				Name:        agentpb.NamespaceDefaultName,
				Description: "Builtin Default Namespace",
			},
		},
	}

	resp, err := s.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
	if err == nil {
		if respErr, ok := resp.(error); ok {
			err = respErr
		}
	}

	if err != nil {
		return fmt.Errorf("failed to create the builtin %q namespace: %v", agentpb.NamespaceDefaultName, err)
	}

	s.logger.Printf("[INFO] consul: Created the builtin namespace %q", agentpb.NamespaceDefaultName)

	return nil
}

func (s *Server) startNamespaceReplication() {
	if s.config.PrimaryDatacenter == "" || s.config.PrimaryDatacenter == s.config.Datacenter {
		// replication shouldn't run in the primary DC
		return
	}

	s.leaderRoutineManager.Start(namespaceReplicationRoutineName, s.namespaceReplicator.Run)
}

func (s *Server) stopNamespaceReplication() {
	// will be a no-op when not started
	s.leaderRoutineManager.Stop(namespaceReplicationRoutineName)
}

func (s *Server) initNamespaceReplicator() error {
	nsReplicatorConfig := ReplicatorConfig{
		Name: "Namespace",
		Delegate: &IndexReplicator{
			Delegate: &NamespaceIndexReplicator{srv: s},
			Logger:   s.logger,
		},
		Rate:   s.config.NamespaceReplicationRate,
		Burst:  s.config.NamespaceReplicationBurst,
		Logger: s.logger,
	}

	var err error
	s.namespaceReplicator, err = NewReplicator(&nsReplicatorConfig)
	if err != nil {
		return err
	}
	return nil
}

type NamespaceIndexReplicator struct {
	srv *Server
}

func (r *NamespaceIndexReplicator) SingularNoun() string {
	return "Namespace"
}

func (r *NamespaceIndexReplicator) PluralNoun() string {
	return "Namespaces"
}

func (r *NamespaceIndexReplicator) MetricName() string {
	return "namespace"
}

func (r *NamespaceIndexReplicator) FetchRemote(lastRemoteIndex uint64) (int, interface{}, uint64, error) {
	req := agentpb.NamespaceListRequest{
		TargetDatacenter: agentpb.TargetDatacenter{Datacenter: r.srv.config.PrimaryDatacenter},
		QueryOptions: agentpb.QueryOptions{
			AllowStale:    true,
			MinQueryIndex: lastRemoteIndex,
			Token:         r.srv.tokens.ReplicationToken(),
		},
	}

	var response agentpb.NamespacesResponse
	if err := r.srv.RPC("Namespace.List", &req, &response); err != nil {
		return 0, nil, 0, err
	}

	return len(response.Namespaces), response.Namespaces, response.QueryMeta.Index, nil
}

func (r *NamespaceIndexReplicator) FetchLocal() (int, interface{}, error) {
	_, local, err := r.srv.fsm.State().NamespaceList(nil)
	if err != nil {
		return 0, nil, err
	}
	return len(local), local, nil
}

func namespaceSort(namespaces []*agentpb.Namespace) {
	sort.Slice(namespaces, func(i, j int) bool {
		return namespaces[i].Name < namespaces[j].Name
	})
}

func (r *NamespaceIndexReplicator) DiffRemoteAndLocalState(localRaw interface{}, remoteRaw interface{}, lastRemoteIndex uint64) (*IndexReplicatorDiff, error) {
	local, ok := localRaw.([]*agentpb.Namespace)
	if !ok {
		return nil, fmt.Errorf("invalid type for local namespaces: %T", localRaw)
	}
	remote, ok := remoteRaw.([]*agentpb.Namespace)
	if !ok {
		return nil, fmt.Errorf("invalid type for remote namespaces: %T", remoteRaw)
	}

	namespaceSort(local)
	namespaceSort(remote)

	var deletions []*agentpb.Namespace
	var updates []*agentpb.Namespace
	var localIdx int
	var remoteIdx int
	for localIdx, remoteIdx = 0, 0; localIdx < len(local) && remoteIdx < len(remote); {
		if local[localIdx].Name == remote[remoteIdx].Name {
			// namespace is in both the local and remote state
			// need to check raft indices
			if remote[remoteIdx].ModifyIndex > lastRemoteIndex {
				// the remote modify index is greater than our last synced
				// index so this needs updating
				updates = append(updates, remote[remoteIdx])
			}

			// increment both indices when equal
			localIdx++
			remoteIdx++
		} else if local[localIdx].Name < remote[remoteIdx].Name {
			// namespace no longer in remote state - needs deleting

			// only actually mark for deletion when we are not already deleting it.
			// this should in general not happen unless replication is in the state
			// of being rate limited. If not then we should pick up the deletion
			// marking in the primary first and mark it locally as being deleted.
			// We want to ensure that we do not re-mark for deletion as it could
			// cause blocking queries to wake up unecessarily.
			if local[localIdx].IsActive() {
				deletions = append(deletions, local[localIdx])
			}

			// increment just the local idx
			localIdx++
		} else {
			// local state doesn't have this namespace - needs updating
			if remote[remoteIdx].IsActive() {
				// Only add to the updates list when its an active ns that we don't have.
				// This check also prevents churning through deleted namespaces in the case
				// where the primary could be taking longer to delete it.
				updates = append(updates, remote[remoteIdx])
			}

			// increment just the remote index
			remoteIdx++
		}
	}

	for ; localIdx < len(local); localIdx++ {
		if local[localIdx].IsActive() {
			deletions = append(deletions, local[localIdx])
		}
	}

	for ; remoteIdx < len(remote); remoteIdx++ {
		updates = append(updates, remote[remoteIdx])
	}

	return &IndexReplicatorDiff{
		NumDeletions: len(deletions),
		Deletions:    deletions,
		NumUpdates:   len(updates),
		Updates:      updates,
	}, nil
}

func (r *NamespaceIndexReplicator) PerformDeletions(ctx context.Context, deletionsRaw interface{}) (exit bool, err error) {
	// Note that this function marks namespaces for deletion but does not itself actually remove them.
	// The DiffRemoteAndLocalState function will only create a deletions list with namespaces that
	// at the time were not already marked for deletion.
	deletions, ok := deletionsRaw.([]*agentpb.Namespace)
	if !ok {
		return false, fmt.Errorf("invalid type for namespace deletions list: %T", deletionsRaw)
	}

	ticker := time.NewTicker(time.Second / time.Duration(r.srv.config.NamespaceReplicationApplyLimit))
	defer ticker.Stop()

	for i := 0; i < len(deletions); i += namespaceBatchWriteSize {
		var batch []*agentpb.Namespace

		if i+namespaceBatchWriteSize > len(deletions) {
			batch = deletions[i:]
		} else {
			batch = deletions[i : i+namespaceBatchWriteSize]
		}

		deletionTime := time.Now().UTC()
		for _, ns := range batch {
			ns.DeletedAt = &deletionTime
		}

		req := agentpb.NamespaceRaftWriteRequest{
			Namespaces: batch,
		}

		resp, err := r.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
		if err != nil {
			return false, err
		}
		if respErr, ok := resp.(error); ok {
			return false, respErr
		}

		// wait for when we can apply the next batch
		if i+namespaceBatchWriteSize < len(deletions) {
			select {
			case <-ctx.Done():
				return true, nil
			case <-ticker.C:
				// do nothing - ready for the next batch
			}
		}
	}

	return false, nil
}

func (r *NamespaceIndexReplicator) PerformUpdates(ctx context.Context, updatesRaw interface{}) (exit bool, err error) {
	updates, ok := updatesRaw.([]*agentpb.Namespace)
	if !ok {
		return false, fmt.Errorf("invalid type for namespace updates list: %T", updatesRaw)
	}

	ticker := time.NewTicker(time.Second / time.Duration(r.srv.config.NamespaceReplicationApplyLimit))
	defer ticker.Stop()

	for i := 0; i < len(updates); i += namespaceBatchWriteSize {
		var batch []*agentpb.Namespace

		if i+namespaceBatchWriteSize > len(updates) {
			batch = updates[i:]
		} else {
			batch = updates[i : i+namespaceBatchWriteSize]
		}

		req := agentpb.NamespaceRaftWriteRequest{
			Namespaces: batch,
		}

		resp, err := r.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
		if err != nil {
			return false, err
		}
		if respErr, ok := resp.(error); ok {
			return false, respErr
		}

		// wait for when we can apply the next batch
		if i+namespaceBatchWriteSize < len(updates) {
			select {
			case <-ctx.Done():
				return true, nil
			case <-ticker.C:
				// do nothing - ready for the next batch
			}
		}
	}

	return false, nil
}
