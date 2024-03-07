//go:build consulent

package consul

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/internal/protoutil"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/proto/private/pbcommon"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/serf/serf"

	memdb "github.com/hashicorp/go-memdb"
	"golang.org/x/time/rate"

	"github.com/hashicorp/consul/agent/structs"
)

const (
	namespaceBatchWriteSize                 = 128 // number of namespace writes to batch into a single request
	namespaceReplicationRoutineName         = "namespace replication"
	namespaceDeletionRoutineName            = "namespace deferred deletion"
	partitionDeletionRoutineName            = "partition deferred deletion"
	partitionWANFederationToggleRoutineName = "partition and wan federation toggle"
	wanSerfMembershipSyncRoutineName        = "wan serf membership sync"

	namespacesNotSupportedMessage = "Not all servers in the datacenter support namespaces - preventing replication"
)

var (
	namespacesNotSupported = namespacesNotSupportedError{}
)

type namespacesNotSupportedError struct{}

func (e namespacesNotSupportedError) Error() string {
	return namespacesNotSupportedMessage
}

func isNamespaceNotSupportedError(err error) bool {
	return strings.Contains(err.Error(), namespacesNotSupportedMessage)
}

func (s *Server) initLeaderNamespaces() error {
	// we only inject Namespaces in the primary datacenter
	if s.config.PrimaryDatacenter != s.config.Datacenter {
		return nil
	}

	if !s.DatacenterSupportsNamespaces() {
		s.logger.Warn("not initializing the namespace - server versions not new enough", "namespace", pbnamespace.DefaultName)
		return nil
	}

	// This function only initializes the default namespace in the default partition.
	// Namespaces for non-default partitions are initialized elsewhere.
	_, ns, err := s.fsm.State().NamespaceRead(nil, state.Query{
		Value:          pbnamespace.DefaultName,
		EnterpriseMeta: acl.EnterpriseMeta{Partition: acl.DefaultPartitionName},
	})
	if err != nil {
		return fmt.Errorf("failed to lookup the builtin %q namespace: %v", pbnamespace.DefaultName, err)
	}

	// abort without error if the namespace already exists
	if ns != nil {
		return nil
	}

	req := pbnamespace.NamespaceRaftWriteRequest{
		Namespaces: []*pbnamespace.Namespace{
			{
				Name:        pbnamespace.DefaultName,
				Description: "Builtin Default Namespace",
			},
		},
	}

	_, err = s.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
	if err != nil {
		return fmt.Errorf("failed to create the builtin %q namespace: %v", pbnamespace.DefaultName, err)
	}

	s.logger.Info("Created the builtin namespace", "namespace", pbnamespace.DefaultName)

	return nil
}

func (s *Server) initLeaderPartitions() error {
	if !s.partitionBackend.ServersSupportPartitions() {
		s.logger.Warn("not initializing the default partition - server versions not new enough", "partition", pbpartition.DefaultName)
		return nil
	}

	_, ns, err := s.fsm.State().PartitionRead(nil, pbpartition.DefaultName)
	if err != nil {
		return fmt.Errorf("failed to lookup the builtin %q partition: %v", pbpartition.DefaultName, err)
	}

	// abort without error if the partition already exists
	if ns != nil {
		return nil
	}

	req := pbpartition.PartitionWriteRequest{
		Partition: &pbpartition.Partition{
			Name:        pbpartition.DefaultName,
			Description: "Builtin Default Partition",
		},
	}

	resp, err := s.raftApplyProtobuf(structs.PartitionWriteRequestType, &req)
	if err == nil {
		if respErr, ok := resp.(error); ok {
			err = respErr
		}
	}

	if err != nil {
		return fmt.Errorf("failed to create the builtin %q partition: %v", pbpartition.DefaultName, err)
	}

	s.logger.Info("Created the builtin partition", "partition", pbpartition.DefaultName)

	return nil
}

func (s *Server) startNamespaceReplication(ctx context.Context) {
	if s.InPrimaryDatacenter() {
		// replication should not run in the primary DC
		return
	}

	s.leaderRoutineManager.Start(ctx, namespaceReplicationRoutineName, s.namespaceReplicator.Run)
}

func (s *Server) stopNamespaceReplication() {
	// will be a no-op when not started
	s.leaderRoutineManager.Stop(namespaceReplicationRoutineName)
}

func (s *Server) startTenancyDeferredDeletion(ctx context.Context) {
	s.leaderRoutineManager.Start(ctx, namespaceDeletionRoutineName, s.runNamespaceDeletions)
	if s.InPrimaryDatacenter() {
		// Partitions only can be created in the primary datacenter.
		s.leaderRoutineManager.Start(ctx, partitionDeletionRoutineName, s.runPartitionDeletions)
	}
}

func (s *Server) stopTenancyDeferredDeletion() {
	// will be a no-op when not started
	s.leaderRoutineManager.Stop(namespaceDeletionRoutineName)
	s.leaderRoutineManager.Stop(partitionDeletionRoutineName)
}

func (s *Server) initNamespaceReplicator() error {
	nsReplicatorConfig := ReplicatorConfig{
		Name: logging.Namespace,
		Delegate: &IndexReplicator{
			Delegate: &NamespaceIndexReplicator{srv: s},
			Logger:   s.loggers.Named(logging.Replication).Named(logging.Namespace),
		},
		Rate:             s.config.NamespaceReplicationRate,
		Burst:            s.config.NamespaceReplicationBurst,
		Logger:           s.logger,
		SuppressErrorLog: isNamespaceNotSupportedError,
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
	return "namespaces"
}

func (r *NamespaceIndexReplicator) FetchRemote(lastRemoteIndex uint64) (int, interface{}, uint64, error) {
	if !r.srv.DatacenterSupportsNamespaces() {
		return 0, nil, 0, namespacesNotSupported
	}

	if r.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true) != nil {
		return 0, nil, 0, namespacesNotSupported
	}

	// NOTE: Since the only replicated namespaces are those in the default
	// partition, the default partition name is directly referenced throughout
	// this file.

	req := pbnamespace.NamespaceListRequest{
		Partition:        pbpartition.DefaultName,
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: r.srv.config.PrimaryDatacenter},
		QueryOptions: &pbcommon.QueryOptions{
			AllowStale:    true,
			MinQueryIndex: lastRemoteIndex,
			Token:         r.srv.tokens.ReplicationToken(),
		},
	}

	var response pbnamespace.NamespacesResponse
	if err := r.srv.RPC(context.Background(), "Namespace.List", &req, &response); err != nil {
		return 0, nil, 0, err
	}

	return len(response.Namespaces), response.Namespaces, response.QueryMeta.Index, nil
}

func (r *NamespaceIndexReplicator) FetchLocal() (int, interface{}, error) {
	_, local, err := r.srv.fsm.State().NamespaceList(nil, pbpartition.DefaultName)
	if err != nil {
		return 0, nil, err
	}
	return len(local), local, nil
}

func namespaceSort(namespaces []*pbnamespace.Namespace) {
	sort.Slice(namespaces, func(i, j int) bool {
		return namespaces[i].Name < namespaces[j].Name
	})
}

func (r *NamespaceIndexReplicator) DiffRemoteAndLocalState(localRaw interface{}, remoteRaw interface{}, lastRemoteIndex uint64) (*IndexReplicatorDiff, error) {
	local, ok := localRaw.([]*pbnamespace.Namespace)
	if !ok {
		return nil, fmt.Errorf("invalid type for local namespaces: %T", localRaw)
	}
	remote, ok := remoteRaw.([]*pbnamespace.Namespace)
	if !ok {
		return nil, fmt.Errorf("invalid type for remote namespaces: %T", remoteRaw)
	}

	namespaceSort(local)
	namespaceSort(remote)

	var deletions []*pbnamespace.Namespace
	var updates []*pbnamespace.Namespace
	var localIdx int
	var remoteIdx int
	var deletionCompletions []string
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

			// namespaces from the local state store need to be cloned so when we mutate them,
			// the mutation don't affect the instance held by the state store.
			ns := protoutil.Clone[*pbnamespace.Namespace](local[localIdx])
			if local[localIdx].IsActive() {
				deletions = append(deletions, ns)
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
			} else {
				deletionCompletions = append(deletionCompletions, remote[remoteIdx].Name)
			}

			// increment just the remote index
			remoteIdx++
		}
	}

	for ; localIdx < len(local); localIdx++ {
		if local[localIdx].IsActive() {
			// namespaces from the local state store need to be cloned so when we mutate them,
			// the mutation don't affect the instance held by the state store.
			ns := proto.Clone(local[localIdx]).(*pbnamespace.Namespace)
			deletions = append(deletions, ns)
		}
	}

	for ; remoteIdx < len(remote); remoteIdx++ {
		if remote[remoteIdx].IsActive() {
			updates = append(updates, remote[remoteIdx])
		} else {
			deletionCompletions = append(deletionCompletions, remote[remoteIdx].Name)
		}
	}

	for _, nsName := range deletionCompletions {
		if r.srv.namespaceDeletionStatusLimiter.Allow() {
			// we keep sending these events so long as the primary has yet to fully delete it
			r.srv.sendNamespaceDeletionCompletion(nsName, pbpartition.DefaultName)
		}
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
	deletions, ok := deletionsRaw.([]*pbnamespace.Namespace)
	if !ok {
		return false, fmt.Errorf("invalid type for namespace deletions list: %T", deletionsRaw)
	}

	ticker := time.NewTicker(time.Second / time.Duration(r.srv.config.NamespaceReplicationApplyLimit))
	defer ticker.Stop()

	for i := 0; i < len(deletions); i += namespaceBatchWriteSize {
		var batch []*pbnamespace.Namespace

		if i+namespaceBatchWriteSize > len(deletions) {
			batch = deletions[i:]
		} else {
			batch = deletions[i : i+namespaceBatchWriteSize]
		}

		deletionTime := time.Now().UTC()
		for _, ns := range batch {
			ns.DeletedAt = timestamppb.New(deletionTime)
		}

		req := pbnamespace.NamespaceRaftWriteRequest{
			Namespaces: batch,
		}

		_, err := r.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
		if err != nil {
			return false, err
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
	updates, ok := updatesRaw.([]*pbnamespace.Namespace)
	if !ok {
		return false, fmt.Errorf("invalid type for namespace updates list: %T", updatesRaw)
	}

	ticker := time.NewTicker(time.Second / time.Duration(r.srv.config.NamespaceReplicationApplyLimit))
	defer ticker.Stop()

	for i := 0; i < len(updates); i += namespaceBatchWriteSize {
		var batch []*pbnamespace.Namespace

		if i+namespaceBatchWriteSize > len(updates) {
			batch = updates[i:]
		} else {
			batch = updates[i : i+namespaceBatchWriteSize]
		}

		req := pbnamespace.NamespaceRaftWriteRequest{
			Namespaces:         batch,
			AllowMissingACLIDs: true,
		}

		_, err := r.srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &req)
		if err != nil {
			return false, err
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

// removeNamespaceAndData returns true if the contents of the namespace and
// the namespace itself was deleted.
func (s *Server) removeNamespaceAndData(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) bool {
	// The primary datacenter can delete whatever it likes within any namespace
	// (global or non-global) while secondary datacenters need to wait until
	// the deletes are replicated to them through existing mechanisms.
	//
	// Non-default partitions aren't replicated, so they can delete whatever
	// they like as well.
	var (
		canWeDeleteGlobalData           = s.InPrimaryDatacenter() || !entMeta.InDefaultPartition()
		shouldWaitForSecondaryDeletions = s.InPrimaryDatacenter() && entMeta.InDefaultPartition()
		shouldSendSecondaryDeletion     = !s.InPrimaryDatacenter() && entMeta.InDefaultPartition()
	)

	namespaceLogger := s.loggers.Named(logging.Namespace).With("partition", entMeta.Partition).With("namespace", entMeta.Namespace)
	// we can delete the ns unless we have a good reason not to.
	canDelete := true

	// delete the namespaced ACL Tokens
	if globalDataRemains, err := s.deleteAllACLTokensInNamespace(ctx, limiter, entMeta, canWeDeleteGlobalData); err != nil {
		namespaceLogger.Error("Failed to remove ACL Tokens for namespace", "error", err)
		return false
	} else if globalDataRemains {
		namespaceLogger.Debug("Global ACL Tokens still exist for namespace - deferring namespace deletion")
		canDelete = false
	}

	// delete the namespaced ACL Roles
	if globalDataRemains, err := s.deleteAllACLRolesInNamespace(ctx, limiter, entMeta, canWeDeleteGlobalData); err != nil {
		namespaceLogger.Error("Failed to remove ACL Roles for namespace", "error", err)
		return false
	} else if globalDataRemains {
		namespaceLogger.Debug("Global ACL Roles still exist for namespace - deferring namespace deletion")
		canDelete = false
	}

	// delete the namespaced ACL Policies
	if globalDataRemains, err := s.deleteAllACLPoliciesInNamespace(ctx, limiter, entMeta, canWeDeleteGlobalData); err != nil {
		namespaceLogger.Error("Failed to remove ACL Policies for namespace", "error", err)
		return false
	} else if globalDataRemains {
		namespaceLogger.Debug("Global ACL Policies still exist for namespace - deferring namespace deletion")
		canDelete = false
	}

	// delete the namespaced ACL BindingRules
	if err := s.deleteAllACLBindingRulesInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove ACL Binding Rules for namespace", "error", err)
		return false
	}

	// delete the namespaced ACL AuthMethods
	if err := s.deleteAllACLAuthMethodsInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove ACL Auth Methods for namespace", "error", err)
		return false
	}

	// delete the namespaced KV entries
	if err := s.deleteAllKVSInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove KV entries for namespace", "error", err)
		return false
	}

	// delete the namespaced Sessions
	if err := s.deleteAllSessionsInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove Sessions for namespace", "error", err)
		return false
	}

	// delete the namespaced Config entries
	if err := s.deleteAllConfigEntriesInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove Config entries for namespace", "error", err)
		return false
	}

	// delete namespaced services
	if err := s.deleteAllServicesInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove Services for namespace", "error", err)
		return false
	}

	// delete namespaced checks
	// In theory removal of the services first should have the side effect of removing the checks as well
	// and therefore this shouldn't be needed. In that case this would become a no-op as no checks should
	// still exist. However its good to have this in place to ensure things get removed properly even if
	// the underlying FSM doesn't delete all service checks in future, or we introduce other namespaced checks.
	if err := s.deleteAllChecksInNamespace(ctx, limiter, entMeta); err != nil {
		namespaceLogger.Error("Failed to remove Checks for namespace", "error", err)
		return false
	}

	// delete namespaced resources
	if err := s.deleteAllV2ResourcesInScope(ctx, limiter, entMeta, resource.ScopeNamespace); err != nil {
		namespaceLogger.Error("Failed to remove Resources for namespace", "error", err)
		return false
	}
	// global data still remains - must defer namespace deletion for longer
	if !canDelete {
		return false
	}

	if shouldWaitForSecondaryDeletions {
		// ensure the Primary waits for all secondaries to complete their deletion
		_, status, err := s.fsm.State().NamespaceDeletionStatus(nil, state.Query{Value: entMeta.Namespace, EnterpriseMeta: entMeta})
		if err != nil {
			namespaceLogger.Error("Failed to retrieve secondary datacenter deletion statuses for namespace", "error", err)
			return false
		}

		// this should never happen but we can't do much if it does
		if status == nil {
			return false
		}

		dcs := s.router.GetDatacenters()

		for _, dc := range dcs {
			if dc == s.config.Datacenter {
				continue
			}

			if status, ok := status.Statuses[dc]; !ok || !status.Complete {
				namespaceLogger.Debug("datacenter has yet to delete namespace - deferring deletion", "datacenter", dc)
				return false
			}
		}
	}

	if err := limiter.Wait(ctx); err != nil {
		return false
	}

	req := pbnamespace.NamespaceRaftDeleteRequest{
		Names:     []string{entMeta.Namespace},
		Partition: entMeta.Partition,
	}

	_, err := s.raftApplyProtobuf(structs.NamespaceDeleteRequestType, &req)
	if err != nil {
		namespaceLogger.Error("failed to apply full namespace deletion", "error", err)
		return false
	}

	if shouldSendSecondaryDeletion {
		s.sendNamespaceDeletionCompletion(entMeta.Namespace, entMeta.Partition)
	}

	return true
}

func (s *Server) runNamespaceDeletions(ctx context.Context) error {
	namespaceLogger := s.loggers.Named(logging.Namespace)

	// This limiter's purpose is to control the rate of deletion rounds - this is to keep the utilization from
	// getting out of control in the even we have found stuff to delete but cannot delete the ns yet due to
	// needing to wait for replicated global data to be deleted via the usual means.
	roundLimiter := rate.NewLimiter(s.config.NamespaceDeletionRoundRate, s.config.NamespaceDeletionRoundBurst)

	// This limiter's purpose is to control the rate of raft applies caused by the deferred deletion
	// process. This includes deletion of the namespaces themselves in addition to any namespaced data
	raftLimiter := rate.NewLimiter(s.config.NamespaceDeletionApplyRate, int(s.config.NamespaceDeletionApplyRate))
	for {
		if err := roundLimiter.Wait(ctx); err != nil {
			return err
		}

		// actually run the deletion here

		state := s.fsm.State()

		err := MaybeDeleteNamespaces(ctx, state, func(ctx context.Context, entMeta acl.EnterpriseMeta) {
			s.removeNamespaceAndData(ctx, raftLimiter, entMeta)
		})
		if err != nil {
			namespaceLogger.Warn("encountered an error while searching for deleted namespaces", "error", err)
			continue
		}
	}
}

func MaybeDeleteNamespaces(ctx context.Context, state *state.Store, removeNamespaceAndData func(ctx context.Context, entMeta acl.EnterpriseMeta)) error {
	ws := memdb.NewWatchSet()
	_, namespaceStatuses, err := state.NamespaceListDeletionStatus(ws)
	if err != nil {
		return err
	}

	// Normally any deleted namespace would have an associated status where we track deletion. We had a bug where
	// namespaces where marked for deletion by mutating the pointer held by memdb which result into the namespace
	// being marked for deletion without an associate status. That would make deleting those namespaces impossible
	// if we only watch status.
	// instead we watch both and we dedup to make sure we delete each entry once.
	_, namespaces, err := state.NamespaceListDeleted(ws)
	if err != nil {
		return err
	}

	if len(namespaceStatuses) == 0 && len(namespaces) == 0 {
		ws.Add(state.AbandonCh())

		// wait for a namespace to be deleted or the routine to be cancelled
		ws.WatchCtx(ctx)
		return err
	}

	nsLinks := dedupNamespacesAndStatuses(namespaces, namespaceStatuses)
	for _, ns := range nsLinks {
		entMeta := acl.EnterpriseMeta{Partition: ns.Partition, Namespace: ns.Name}
		removeNamespaceAndData(ctx, entMeta)
	}
	return nil
}

type nsLinkType struct {
	Name      string
	Partition string
}

func dedupNamespacesAndStatuses(namespaces []*pbnamespace.Namespace, statuses []*pbnamespace.NamespaceDeletionStatus) map[string]nsLinkType {
	links := make(map[string]nsLinkType)
	for _, ns := range namespaces {
		links[ns.Name+ns.Partition] = nsLinkType{Name: ns.Name, Partition: ns.Partition}
	}
	for _, ns := range statuses {
		links[ns.Name+ns.Partition] = nsLinkType{Name: ns.Name, Partition: ns.Partition}
	}
	return links
}

func (s *Server) runPartitionDeletions(ctx context.Context) error {
	partitionLogger := s.loggers.Named(logging.Partition)

	// This limiter's purpose is to control the rate of deletion rounds - this is to keep the utilization from
	// getting out of control in the even we have found stuff to delete but cannot delete the partition yet due to
	// needing to wait for replicated global data to be deleted via the usual means.
	roundLimiter := rate.NewLimiter(s.config.NamespaceDeletionRoundRate, s.config.NamespaceDeletionRoundBurst)

	// This limiter's purpose is to control the rate of raft applies caused by the deferred deletion
	// process. This includes deletion of the namespaces themselves in addition to any namespaced data
	raftLimiter := rate.NewLimiter(s.config.NamespaceDeletionApplyRate, int(s.config.NamespaceDeletionApplyRate))
	for {
		if err := roundLimiter.Wait(ctx); err != nil {
			return err
		}

		// actually run the deletion here
		ws := memdb.NewWatchSet()
		state := s.fsm.State()
		_, partitions, err := state.PartitionListDeleted(ws)
		if err != nil {
			partitionLogger.Warn("encountered an error while searching for deleted partitions", "error", err)
			continue
		}

		if len(partitions) == 0 {
			ws.Add(state.AbandonCh())

			// wait for a partition to be deleted or the routine to be cancelled
			ws.WatchCtx(ctx)
			continue
		}

		for _, partition := range partitions {
			s.removePartitionAndData(ctx, raftLimiter, partition.Name)
		}
	}
}

func (s *Server) removePartitionAndData(ctx context.Context, limiter *rate.Limiter, partition string) {
	partitionLogger := s.loggers.Named(logging.Partition).With("partition", partition)

	_, namespaces, err := s.fsm.State().NamespaceList(nil, partition)
	if err != nil {
		partitionLogger.Warn("encountered an error while searching for namespaces in deleted partition", "error", err)
		return
	}

	// we can delete the partition unless we have a good reason not to.
	canDelete := true

	// Clean up namespaces
	for _, ns := range namespaces {
		entMeta := acl.EnterpriseMeta{Partition: ns.Partition, Namespace: ns.Name}
		if !s.removeNamespaceAndData(ctx, limiter, entMeta) {
			canDelete = false
		}
	}

	if !canDelete {
		partitionLogger.Debug("Namespaces still exist for partition - deferring partition deletion")
		return
	}

	// delete partitioned resources
	if err := s.deleteAllV2ResourcesInScope(ctx, limiter, acl.EnterpriseMeta{Partition: partition}, resource.ScopePartition); err != nil {
		partitionLogger.Error("Failed to remove Resources for namespace", "error", err)
		canDelete = false
	}

	// delete partitioned nodes only after anything that might reference them in a namespace is gone
	if err := s.deleteAllNodes(ctx, limiter, acl.EnterpriseMeta{Partition: partition}, structs.DefaultPeerKeyword); err != nil {
		partitionLogger.Error("Failed to remove Nodes for partition", "error", err)
		canDelete = false
	}

	if !canDelete {
		partitionLogger.Debug("Some partitioned data still exists for partition - deferring partition deletion")
		return
	}

	req := pbpartition.PartitionDeleteRequest{
		Name: partition,
	}

	if _, err := s.raftApplyProtobuf(structs.PartitionDeleteRequestType, &req); err != nil {
		partitionLogger.Error("failed to apply partition deletion", "error", err)
	}
}

func (s *Server) sendNamespaceDeletionCompletion(name string, partition string) {
	namespaceLogger := s.loggers.Named(logging.Namespace).With("namespace", name).With("partition", partition)
	// update the deletion status with the primary DC
	req := pbnamespace.NamespaceDeletionStatusUpdate{
		Name:              name,
		Partition:         partition,
		UpdatedDatacenter: s.config.Datacenter,
		Status: &pbnamespace.NamespaceDatacenterDeletionStatus{
			Complete: true,
		},
		TargetDatacenter: &pbcommon.TargetDatacenter{Datacenter: s.config.PrimaryDatacenter},
		WriteRequest:     &pbcommon.WriteRequest{Token: s.tokens.ReplicationToken()},
	}

	var out struct{}
	if err := s.forwardDC("Namespace.UpdateDeletionStatus", s.config.PrimaryDatacenter, &req, &out); err != nil {
		namespaceLogger.Error("failed to update deletion status with the primary datacenter", "error", err)
	}
}

func (s *Server) deleteAllACLTokensInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta, global bool) (bool, error) {
	// nolint:staticcheck
	_, tokens, err := s.fsm.State().ACLTokenList(nil, true, true, "", "", "", nil, &entMeta)
	if err != nil {
		return false, err
	} else if len(tokens) == 0 {
		return false, nil
	}

	globalDataRemains := false
	i := 0
	for {
		req := structs.ACLTokenBatchDeleteRequest{
			TokenIDs: make([]string, 0, aclBatchDeleteSize),
		}

		for batchSize := 0; batchSize < aclBatchDeleteSize && i < len(tokens); i++ {
			token := tokens[i]

			if !global && !token.Local {
				// not in the primary DC so we cannot delete global tokens
				// those deletions need to get pushed down via ACL replication
				globalDataRemains = true
				continue
			}

			// All namespaced tokens (in non-default namespaces that can be deleted must have accessor ids)
			req.TokenIDs = append(req.TokenIDs, token.AccessorID)
			batchSize++
		}

		if len(req.TokenIDs) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return false, err
			}

			_, err := s.raftApplyMsgpack(structs.ACLTokenDeleteRequestType, &req)
			if err != nil {
				return false, err
			}
		} else {
			return globalDataRemains, nil
		}
	}
}

func (s *Server) deleteAllACLPoliciesInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta, global bool) (bool, error) {
	_, policies, err := s.fsm.State().ACLPolicyList(nil, &entMeta)
	if err != nil {
		return false, err
	} else if len(policies) == 0 {
		return false, nil
	} else if !global {
		// in a secondary DC and we must wait for the ACL replication to delete the policies
		return true, nil
	}

	i := 0
	for {
		req := structs.ACLPolicyBatchDeleteRequest{
			PolicyIDs: make([]string, 0, aclBatchDeleteSize),
		}

		for batchSize := 0; batchSize < aclBatchDeleteSize && i < len(policies); i++ {
			policy := policies[i]

			req.PolicyIDs = append(req.PolicyIDs, policy.ID)
			batchSize++
		}

		if len(req.PolicyIDs) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return false, err
			}

			_, err := s.raftApplyMsgpack(structs.ACLPolicyDeleteRequestType, &req)
			if err != nil {
				return false, err
			}
		} else {
			return false, nil
		}
	}
}

func (s *Server) deleteAllACLRolesInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta, global bool) (bool, error) {
	_, roles, err := s.fsm.State().ACLRoleList(nil, "", &entMeta)
	if err != nil {
		return false, err
	} else if len(roles) == 0 {
		return false, nil
	} else if !global {
		// in a secondary DC and we must wait for ACL replication to delete the roles
		return true, nil
	}

	i := 0
	for {
		req := structs.ACLRoleBatchDeleteRequest{
			RoleIDs: make([]string, 0, aclBatchDeleteSize),
		}

		for batchSize := 0; batchSize < aclBatchDeleteSize && i < len(roles); i++ {
			role := roles[i]

			req.RoleIDs = append(req.RoleIDs, role.ID)
			batchSize++
		}

		if len(req.RoleIDs) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return false, err
			}

			_, err := s.raftApplyMsgpack(structs.ACLRoleDeleteRequestType, &req)
			if err != nil {
				return false, err
			}
		} else {
			return false, nil
		}
	}
}

func (s *Server) deleteAllACLBindingRulesInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	_, rules, err := s.fsm.State().ACLBindingRuleList(nil, "", &entMeta)
	if err != nil {
		return err
	} else if len(rules) == 0 {
		return nil
	}

	i := 0
	for {
		req := structs.ACLBindingRuleBatchDeleteRequest{
			BindingRuleIDs: make([]string, 0, aclBatchDeleteSize),
		}

		for batchSize := 0; batchSize < aclBatchDeleteSize && i < len(rules); i++ {
			rule := rules[i]

			req.BindingRuleIDs = append(req.BindingRuleIDs, rule.ID)
			batchSize++
		}

		if len(req.BindingRuleIDs) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.ACLBindingRuleDeleteRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			return nil
		}
	}
}

func (s *Server) deleteAllACLAuthMethodsInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	_, methods, err := s.fsm.State().ACLAuthMethodList(nil, &entMeta)
	if err != nil {
		return err
	} else if len(methods) == 0 {
		return nil
	}

	i := 0
	for {
		req := structs.ACLAuthMethodBatchDeleteRequest{
			AuthMethodNames: make([]string, 0, aclBatchDeleteSize),
			EnterpriseMeta:  entMeta,
		}

		for batchSize := 0; batchSize < aclBatchDeleteSize && i < len(methods); i++ {
			method := methods[i]

			req.AuthMethodNames = append(req.AuthMethodNames, method.Name)
			batchSize++
		}

		if len(req.AuthMethodNames) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.ACLAuthMethodDeleteRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			return nil
		}
	}
}

func (s *Server) deleteAllKVSInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	// Same as ACL batch upsert size
	kvBatchSizeBytes := 256 * 1024

	_, keys, err := s.fsm.State().KVSList(nil, "", &entMeta)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}

	i := 0
	for {
		var ops structs.TxnOps
		for batchSize := 0; batchSize < kvBatchSizeBytes && i < len(keys); i++ {
			entry := *keys[i]

			op := structs.TxnOp{
				KV: &structs.TxnKVOp{
					Verb:   api.KVDelete,
					DirEnt: entry,
				},
			}
			ops = append(ops, &op)

			// Add entries to the transaction until it reaches the max batch size
			batchSize += len(entry.Value) + len(entry.Namespace) + len(entry.Partition)
		}

		// Send each batch as a TXN Req to avoid sending one at a time
		req := structs.TxnRequest{
			Datacenter: s.config.Datacenter,
			Ops:        ops,
		}
		if len(req.Ops) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.TxnRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			break
		}
	}

	// TODO(partitions,namespaces) decide what do to about tombstones

	return nil
}

func (s *Server) deleteAllSessionsInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	// Same as ACL batch size
	sessionBatchDeleteSize := 4096

	_, sessions, err := s.fsm.State().SessionList(nil, &entMeta)
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		return nil
	}

	i := 0
	for {
		var ops structs.TxnOps
		for batchSize := 0; batchSize < sessionBatchDeleteSize && i < len(sessions); i++ {
			session := *sessions[i]

			op := structs.TxnOp{
				Session: &structs.TxnSessionOp{
					Verb:    api.SessionDelete,
					Session: session,
				},
			}
			ops = append(ops, &op)
			batchSize++
		}

		// Send each batch as a TXN Req to avoid sending one at a time
		req := structs.TxnRequest{
			Datacenter: s.config.Datacenter,
			Ops:        ops,
		}
		if len(req.Ops) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.TxnRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			break
		}
	}

	// Delete namespace key from lock delay map
	s.fsm.State().DeleteLockDelayNamespace(entMeta.Namespace)

	return nil
}

func (s *Server) deleteAllConfigEntriesInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	_, entries, err := s.fsm.State().ConfigEntries(nil, &entMeta)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}

	var merr error
	for _, entry := range entries {
		if err := limiter.Wait(ctx); err != nil {
			return err
		}

		req := structs.ConfigEntryRequest{
			Op:         structs.ConfigEntryDelete,
			Datacenter: s.config.Datacenter,
			Entry:      entry,
		}

		_, err := s.raftApplyMsgpack(structs.ConfigEntryRequestType, &req)
		if err != nil {
			merr = multierror.Append(merr, fmt.Errorf("Failed to apply config entry delete: %w", err))
		}
	}

	return merr
}

func (s *Server) deleteAllV2ResourcesInScope(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta, scope resource.Scope) error {

	var mErr error
	registrations := s.registry.Types()

	for _, r := range registrations {
		// Avoid deleting tombstone as they need to outlive the namespace
		if resource.EqualType(r.Type, resource.TypeV1Tombstone) {
			continue
		}
		// Only delete resources that are namespace scoped
		if r.Scope != scope {
			continue
		}

		// Only attempt to delete v2 namespaces if the server is configured to use v2 tenancy
		if !s.useV2Tenancy && resource.EqualType(r.Type, pbtenancy.NamespaceType) {
			continue
		}

		//TODO(peering): maybe make peerName normalized on the server side?
		listReq := &pbresource.ListRequest{
			Type: r.Type,
			// This is to ensure that peerName is initialized properly.
			Tenancy: &pbresource.Tenancy{
				Partition: entMeta.PartitionOrDefault(),
				Namespace: entMeta.NamespaceOrEmpty(),
			}}

		client := pbresource.NewResourceServiceClient(s.insecureSafeGRPCChan)
		list, err := client.List(ctx, listReq)
		if err != nil {
			return err
		}
		for _, rs := range list.Resources {
			req := &pbresource.DeleteRequest{
				Id: rs.Id,
			}
			_, err := client.Delete(ctx, req)
			if err != nil {
				mErr = multierror.Append(mErr, err)
			}
			if err := limiter.Wait(ctx); err != nil {
				return err
			}
		}
	}

	return mErr
}

func (s *Server) deleteAllServicesInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	// Same as ACL batch upsert size
	serviceBatchSizeBytes := 256 * 1024

	_, checkServiceNodes, err := s.fsm.State().ServiceDump(nil, "", false, &entMeta, structs.DefaultPeerKeyword)
	if err != nil {
		return err
	}
	if len(checkServiceNodes) == 0 {
		return nil
	}

	i := 0
	for {
		var ops structs.TxnOps
		for batchSize := 0; batchSize < serviceBatchSizeBytes && i < len(checkServiceNodes); i++ {
			entry := checkServiceNodes[i]

			op := structs.TxnOp{
				Service: &structs.TxnServiceOp{
					Verb:    api.ServiceDelete,
					Node:    entry.Node.Node,
					Service: structs.NodeService{ID: entry.Service.ID, EnterpriseMeta: entMeta},
				},
			}
			ops = append(ops, &op)

			// Add entries to the transaction until it reaches the max batch size
			batchSize += len(entry.Node.Node) + len(entry.Service.ID) + len(entMeta.Namespace) + len(entMeta.Partition)
		}

		// Send each batch as a TXN Req to avoid sending one at a time
		req := structs.TxnRequest{
			Datacenter: s.config.Datacenter,
			Ops:        ops,
		}
		if len(req.Ops) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.TxnRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			break
		}
	}

	return nil
}

func (s *Server) deleteAllChecksInNamespace(ctx context.Context, limiter *rate.Limiter, entMeta acl.EnterpriseMeta) error {
	// Same as ACL batch upsert size
	checkBatchSizeBytes := 256 * 1024

	_, checks, err := s.fsm.State().ChecksInState(nil, api.HealthAny, &entMeta, structs.TODOPeerKeyword)
	if err != nil {
		return err
	}
	if len(checks) == 0 {
		return nil
	}

	i := 0
	for {
		var ops structs.TxnOps
		for batchSize := 0; batchSize < checkBatchSizeBytes && i < len(checks); i++ {
			entry := checks[i]

			op := structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb:  api.CheckDelete,
					Check: structs.HealthCheck{Node: entry.Node, CheckID: entry.CheckID, EnterpriseMeta: entMeta},
				},
			}
			ops = append(ops, &op)

			// Add entries to the transaction until it reaches the max batch size
			batchSize += len(entry.Node) + len(entry.CheckID) + len(entMeta.Namespace) + len(entMeta.Partition)
		}

		// Send each batch as a TXN Req to avoid sending one at a time
		req := structs.TxnRequest{
			Datacenter: s.config.Datacenter,
			Ops:        ops,
		}
		if len(req.Ops) > 0 {
			if err := limiter.Wait(ctx); err != nil {
				return err
			}

			_, err := s.raftApplyMsgpack(structs.TxnRequestType, &req)
			if err != nil {
				return err
			}
		} else {
			break
		}
	}

	return nil
}

func (s *Server) startWANSerfMembershipSync(ctx context.Context) {
	if s.InPrimaryDatacenter() && s.serfWAN != nil && s.wanMembershipNotifyCh != nil {
		s.leaderRoutineManager.Start(ctx, wanSerfMembershipSyncRoutineName, s.runWANSerfMembershipSync)
	}
}

func (s *Server) stopWANSerfMembershipSync() {
	// will be a no-op when not started
	s.leaderRoutineManager.Stop(wanSerfMembershipSyncRoutineName)
}

func (s *Server) runWANSerfMembershipSync(ctx context.Context) error {
	logger := s.loggers.Named("wan-serf-membership-sync")

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.wanMembershipNotifyCh:
		}

		// scan the pool
		var updatedValue string
		for _, m := range s.serfWAN.Members() {
			if ok, srv := metadata.IsConsulServer(m); ok {
				switch srv.Status {
				case serf.StatusAlive, serf.StatusFailed:
					if srv.Datacenter != s.config.Datacenter {
						updatedValue = "1"
						break
					}
				}
			}
		}

		currentVal, err := s.GetSystemMetadata(structs.SystemMetadataHasWANSerfDatacentersKey)
		if err != nil {
			return err
		}

		if currentVal != updatedValue {
			if updatedValue == "1" {
				logger.Debug("updating system metadata to reflect WAN serf datacenters exist")
			} else {
				logger.Debug("updating system metadata to reflect WAN serf datacenters do not exist")
			}

			// NOTE: We do not block the update of this metadata key if
			// partitions exist due to racy behavior. Instead this data will be
			// corrected after the force-leave-prune of data has evicted the
			// members that caused it to be set to "1".
			if err := s.SetSystemMetadataKey(structs.SystemMetadataHasWANSerfDatacentersKey, updatedValue); err != nil {
				return err
			}
		}
	}
}

func (s *Server) startPartitionWANFederationToggleHelper(ctx context.Context) {
	if s.InPrimaryDatacenter() && s.serfWAN != nil && s.serfWANConfig != nil && s.serfWANConfig.Merge != nil {
		s.leaderRoutineManager.Start(ctx, partitionWANFederationToggleRoutineName, s.runPartitionWANFederationToggleHelper)
	}
}

func (s *Server) stopPartitionWANFederationToggleHelper() {
	// will be a no-op when not started
	s.leaderRoutineManager.Stop(partitionWANFederationToggleRoutineName)
}

func (s *Server) runPartitionWANFederationToggleHelper(ctx context.Context) error {
	logger := s.loggers.Named(logging.Partition).Named("wan-federation-toggle")

	wanMerge := s.serfWANConfig.Merge.(*wanMergeDelegate)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		ws := memdb.NewWatchSet()
		state := s.fsm.State()

		canFederate, err := state.CanJoinDatacenters(ws)
		if err != nil {
			logger.Warn("encountered an error while checking if datacenters can be joined", "error", err)
			continue
		}

		if s.wanFederationPartitionToggleTestingHookFn != nil {
			s.wanFederationPartitionToggleTestingHookFn()
		}

		changed := wanMerge.SetWANFederationDisabled(!canFederate)
		if changed {
			if canFederate {
				logger.Info("re-enabling WAN federation")
			} else {
				logger.Info("disabling WAN federation")
			}
		}

		if !canFederate {
			// There's an inherent race between the first partition being
			// created and us locking down the WAN serf pool, and so there's
			// wiggle room for the following to happen:
			//
			// 1. Create partition X in dc1.
			// 2. Serf WAN join completes in dc1 adding dc2.
			// 3. We lock down Serf WAN to prevent non-dc1 instances from
			//    joining.
			//
			// So in that case we vacuum out any stray nodes that may be
			// present in our pool after that scenario below.
			for _, m := range s.serfWAN.Members() {
				ok, srv := metadata.IsConsulServer(m)
				if ok && srv.Datacenter != s.config.Datacenter {
					logger.Debug("evicting remote datacenter member from WAN serf", "node", m.Name)
					if err := s.serfWAN.RemoveFailedNodePrune(m.Name); err != nil {
						logger.Error("failed to evict remote datacenter WAN member", "node", m.Name, "error", err)
					}
				}
			}
		}

		// if everything was purged correctly, we can wait
		ws.Add(state.AbandonCh())
		ws.WatchCtx(ctx)
	}
}
