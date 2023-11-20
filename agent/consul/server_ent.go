//go:build consulent

package consul

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/armon/go-metrics"
	"github.com/oklog/ulid/v2"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/serf/coordinate"
	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/acl"
	ratectrl "github.com/hashicorp/consul/agent/consul/rate/controller"
	"github.com/hashicorp/consul/agent/consul/reporting"
	"github.com/hashicorp/consul/agent/grpc-internal/services/partition"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/internal/resource"
	"github.com/hashicorp/consul/internal/storage"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto-public/pbresource"
	pbtenancy "github.com/hashicorp/consul/proto-public/pbtenancy/v2beta1"
	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func init() {
	registerEndpoint(func(s *Server) interface{} { return &Namespace{s} })
}

// runEnterpriseRateLimiterConfigEntryController start the rate limiter config controller
func (s *Server) runEnterpriseRateLimiterConfigEntryController() error {
	agentCtx := &lib.StopChannelContext{StopCh: s.shutdownCh}
	err := s.routineManager.Start(agentCtx, "rate limit controller", s.RunRateLimiterController)
	if err != nil {
		return fmt.Errorf("failed to start rate limit controller: %w", err)
	}
	return nil
}

func (s *Server) RunRateLimiterController(ctx context.Context) error {
	logger := s.logger.Named("rate-limiter")
	return ratectrl.NewRateLimiterController(func(k string, n string, m *acl.EnterpriseMeta) (uint64, structs.ConfigEntry, error) {
		i, entry, err := s.fsm.State().ConfigEntry(nil, k, n, m)
		return i, entry, err
	},
		s.publisher, logger, s.incomingRPCLimiter).Run(ctx)
}

func (s *Server) registerEnterpriseGRPCServices(deps Deps, srv *grpc.Server) {
	pbpartition.RegisterPartitionServiceServer(srv, &partition.Service{
		Backend: s.partitionBackend,
		Logger:  deps.Logger.Named("grpc-api.partition"),
	})
}

func (s *Server) enterpriseValidateJoinWAN() error {
	canFederate, err := s.fsm.State().CanJoinDatacenters(nil)
	if err != nil {
		return err
	}
	if !canFederate {
		return fmt.Errorf("WAN federation is disabled")
	}
	return nil
}

// JoinLAN is used to have Consul join the inner-DC pool The target address
// should be another node inside the DC listening on the Serf LAN address
func (s *Server) JoinLAN(addrs []string, entMeta *acl.EnterpriseMeta) (int, error) {
	cluster, ok := s.gossipPartitions.GetSerfPartition(entMeta.PartitionOrDefault())
	if !ok {
		return 0, fmt.Errorf("partition %q not found", entMeta.PartitionOrDefault())
	}
	return cluster.Join(addrs, true)
}

// removeFailedNode is used to remove a failed node from the cluster
//
// if node is empty, just remove wanNode from the WAN
func (s *Server) removeFailedNode(
	removeFn func(*serf.Serf, string) error,
	node, wanNode string,
	entMeta *acl.EnterpriseMeta,
) error {
	partition := entMeta.PartitionOrDefault()
	isDefaultPartition := acl.IsDefaultPartition(partition)

	maybeRemove := func(s *serf.Serf, node string) (bool, error) {
		if !isSerfMember(s, node) {
			return false, nil
		}
		return true, removeFn(s, node)
	}

	var (
		merr     error
		foundAny bool
	)

	if node != "" {
		if serfLAN, ok := s.gossipPartitions.GetSerfPartition(partition); ok {
			if found, err := maybeRemove(serfLAN, node); err != nil {
				merr = multierror.Append(merr, fmt.Errorf("could not remove failed node from LAN partition %q: %w", partition, err))
			} else if found {
				foundAny = true
			}
		}
	}

	if isDefaultPartition {
		if node != "" {
			// Segments only exist in the default partition.
			for segmentName, segment := range s.segmentLAN {
				if found, err := maybeRemove(segment, node); err != nil {
					merr = multierror.Append(merr, fmt.Errorf("could not remove failed node from LAN segment %q: %w", segmentName, err))
				} else if found {
					foundAny = true
				}
			}
		}

		// The WAN only applies to servers which are in the default partition.
		if s.serfWAN != nil {
			if found, err := maybeRemove(s.serfWAN, wanNode); err != nil {
				merr = multierror.Append(merr, fmt.Errorf("could not remove failed node from WAN: %w", err))
			} else if found {
				foundAny = true
			}
		}

		for _, areaID := range s.gossipNetwork.ListAreas() {
			area, ok := s.gossipNetwork.GetArea(areaID)
			if !ok {
				continue
			}

			if found, err := maybeRemove(area, wanNode); err != nil {
				merr = multierror.Append(merr, fmt.Errorf("could not remove failed node from WAN area %q: %w", areaID, err))
			} else if found {
				foundAny = true
			}
		}
	}

	if merr != nil {
		return merr
	}

	if !foundAny {
		return fmt.Errorf("agent: No node found with name '%s'", node)
	}

	return nil
}

// lanPoolAllMembers is used to return the members all partitions and segments.
func (s *Server) lanPoolAllMembers() ([]serf.Member, error) {
	// First dump the members from the default segment/partition.
	members := s.LANMembersInAgentPartition()

	// Add in all of the segmented members.
	for _, segment := range s.segmentLAN {
		for _, member := range segment.Members() {
			// Only add servers from the default segment so they
			// don't show up multiple times.
			if ok, _ := metadata.IsConsulServer(member); ok {
				continue
			}
			members = append(members, member)
		}
	}

	for _, name := range s.gossipPartitions.ListSerfPartitions() {
		if acl.IsDefaultPartition(name) {
			continue // ignore
		}
		cluster, ok := s.gossipPartitions.GetSerfPartition(name)
		if !ok {
			continue // ignore
		}
		for _, member := range cluster.Members() {
			// Only add servers from the default partition so they
			// don't show up multiple times.
			if ok, _ := metadata.IsConsulServer(member); ok {
				continue
			}
			members = append(members, member)
		}
	}
	return members, nil
}

// LANMembers returns the LAN members for one of:
//
// - the requested partition
// - the requested segment
// - all segments
//
// This is limited to segments and partitions that the node is a member of.
func (s *Server) LANMembers(filter LANMemberFilter) ([]serf.Member, error) {
	if err := filter.Validate(); err != nil {
		return nil, err
	}

	if filter.Segment != "" {
		if segment, ok := s.segmentLAN[filter.Segment]; ok {
			return segment.Members(), nil
		}
		return nil, fmt.Errorf("segment %q not found", filter.Segment)
	}

	if filter.AllSegments {
		members := s.LANMembersInAgentPartition()

		for _, segment := range s.segmentLAN {
			for _, member := range segment.Members() {
				// Only add servers from the default segment so they
				// don't show up multiple times.
				if ok, _ := metadata.IsConsulServer(member); ok {
					continue
				}
				members = append(members, member)
			}
		}
		return members, nil
	}

	if cluster, ok := s.gossipPartitions.GetSerfPartition(filter.Partition); ok {
		return cluster.Members(), nil
	}
	return nil, fmt.Errorf("partition %q not found", filter.PartitionOrDefault())
}

func (s *Server) GetMatchingLANCoordinate(partition, segment string) (*coordinate.Coordinate, error) {
	if segment != "" {
		if cluster, ok := s.segmentLAN[segment]; ok {
			return cluster.GetCoordinate()
		}
		return nil, fmt.Errorf("segment %q not found", segment)
	} else {
		if cluster, ok := s.gossipPartitions.GetSerfPartition(partition); ok {
			return cluster.GetCoordinate()
		}
		return nil, fmt.Errorf("partition %q not found", partition)
	}
}

func (s *Server) addEnterpriseLANCoordinates(cs lib.CoordinateSet) error {
	for name, segment := range s.segmentLAN {
		c, err := segment.GetCoordinate()
		if err != nil {
			return err
		}
		cs[name] = c
	}
	return nil
}

func (s *Server) LANSendUserEvent(name string, payload []byte, coalesce bool) error {
	return s.DoWithLANSerfs(
		func(_, _ string, pool *serf.Serf) error {
			return pool.UserEvent(name, payload, coalesce)
		},
		func(poolName, poolKind string, err error) error {
			if poolKind == PoolKindSegment {
				return fmt.Errorf("error broadcasting event to segment %q: %w", poolName, err)
			} else if poolName != pbpartition.DefaultName {
				return fmt.Errorf("error broadcasting event to partition %q: %w", poolName, err)
			}
			return fmt.Errorf("error broadcasting event: %w", err)
		},
	)
}

func (s *Server) DoWithLANSerfs(
	fn func(name, poolKind string, pool *serf.Serf) error,
	errorFn func(name, poolKind string, err error) error,
) error {
	if errorFn == nil {
		errorFn = func(_, _ string, err error) error { return err }
	}
	var merr error

	for _, partition := range s.gossipPartitions.ListSerfPartitions() {
		pool, ok := s.gossipPartitions.GetSerfPartition(partition)
		if ok {
			if err := fn(partition, PoolKindPartition, pool); err != nil {
				merr = multierror.Append(merr, errorFn(partition, PoolKindPartition, err))
			}
		}
	}

	for segment, pool := range s.segmentLAN {
		if err := fn(segment, PoolKindSegment, pool); err != nil {
			merr = multierror.Append(merr, errorFn(segment, PoolKindSegment, err))
		}
	}

	return merr
}

func (s *Server) ListSerfPartitions() ([]string, error) {
	return s.gossipPartitions.ListSerfPartitions(), nil
}

// ListKnownPartitionsWithDefault lists the known partitions from the state
// store, and ensures that the default partition is always represented which
// helps when the feature flag hasn't kicked in yet.
func (s *Server) ListKnownPartitionsWithDefault() ([]string, error) {
	if !s.partitionBackend.ServersSupportPartitions() {
		return []string{pbpartition.DefaultName}, nil
	}

	state := s.fsm.State()
	_, partitions, err := state.PartitionList(nil)
	if err != nil {
		return nil, err
	}

	var (
		hasDefault = false
		out        = make([]string, 0, len(partitions))
	)
	for _, partition := range partitions {
		out = append(out, partition.Name)
		if partition.Name == pbpartition.DefaultName {
			hasDefault = true
		}
	}

	if !hasDefault {
		out = append(out, pbpartition.DefaultName)
	}

	sort.Strings(out)
	return out, nil
}

// reconcile is used to reconcile the differences between Serf membership and
// what is reflected in our strongly consistent store. Mainly we need to ensure
// all live nodes are registered, all failed nodes are marked as such, and all
// left nodes are de-registered.
func (s *Server) reconcile() (err error) {
	defer metrics.MeasureSince([]string{"consul", "leader", "reconcile"}, time.Now())
	defer metrics.MeasureSince([]string{"leader", "reconcile"}, time.Now())

	// This version reconciles across all the segments and partitions, unlike
	// the CE version. Note that lanPoolAllMembers *won't* return the servers
	// multiple times (only for the default segment and partition), so this
	// should be robust to spurious server events in other segments and
	// partitions.
	members, err := s.lanPoolAllMembers()
	if err != nil {
		return err
	}

	// For multiple segments it's possible to have a member that has left one
	// segment and is alive in another. We give priority to alive ones so that
	// we don't flap for that case.
	//
	// This same scenario is not relevant for partitions.
	var (
		// maps are <partition> -> <node> -> <here?>
		knownMembers = make(map[string]map[string]struct{})
		aliveMembers = make(map[string]map[string]struct{})
	)
	for _, member := range members {
		partition := serfMemberPartitionOrDefault(member)
		memberName := strings.ToLower(member.Name)

		knownMembersInPart, ok := knownMembers[partition]
		if !ok {
			knownMembersInPart = make(map[string]struct{})
			knownMembers[partition] = knownMembersInPart
		}
		aliveMembersInPart, ok := aliveMembers[partition]
		if !ok {
			aliveMembersInPart = make(map[string]struct{})
			aliveMembers[partition] = aliveMembersInPart
		}

		knownMembersInPart[memberName] = struct{}{}
		if member.Status == serf.StatusAlive {
			aliveMembersInPart[memberName] = struct{}{}
		}
	}

	// Now we can reconcile, skipping non-alive statuses if that member is
	// alive in some segment.
	for _, member := range members {
		partition := serfMemberPartitionOrDefault(member)
		memberName := strings.ToLower(member.Name)

		_, knownAlive := aliveMembers[partition][memberName]
		if knownAlive && (member.Status != serf.StatusAlive) {
			continue
		}
		if err := s.reconcileMember(member); err != nil {
			return err
		}
	}

	// Iterate over all known partitions and reconcile each one, even if we
	// have no known members so that they get cleaned up properly.
	//
	// Make sure we use the special function to list partitions that forcibly
	// always includes the default even if partitions haven't been fully
	// activated yet.
	partitions, err := s.ListKnownPartitionsWithDefault()
	if err != nil {
		return fmt.Errorf("error listing partitions during reconcile: %w", err)
	}

	for _, name := range partitions {
		if _, ok := knownMembers[name]; !ok {
			knownMembers[name] = make(map[string]struct{})
		}
	}

	// Reconcile any members that have been reaped while we were not the leader.
	for partition, knownMembersInPart := range knownMembers {
		if err := s.reconcileReaped(knownMembersInPart, structs.NodeEnterpriseMetaInPartition(partition)); err != nil {
			return fmt.Errorf("error reconciling reaped members in partition=%q: %w", partition, err)
		}
	}
	return nil
}

func (s *Server) addEnterpriseStats(stats map[string]map[string]string) {
	for _, id := range s.gossipNetwork.ListAreas() {
		cluster, ok := s.gossipNetwork.GetArea(id)
		if !ok {
			continue
		}
		stats["serf_area_"+string(id)] = cluster.Stats()
	}

	for name, cluster := range s.segmentLAN {
		stats["serf_segment_"+name] = cluster.Stats()
	}

	for _, name := range s.gossipPartitions.ListSerfPartitions() {
		if acl.IsDefaultPartition(name) {
			continue // already present as "serf_lan"
		}
		cluster, ok := s.gossipPartitions.GetSerfPartition(name)
		if !ok {
			continue
		}
		stats["serf_partition_"+name] = cluster.Stats()
	}
}

func serfMemberPartitionOrDefault(member serf.Member) string {
	return acl.PartitionOrDefault(member.Tags["ap"])
}

func getSerfMemberEnterpriseMeta(member serf.Member) *acl.EnterpriseMeta {
	return structs.NodeEnterpriseMetaInPartition(
		serfMemberPartitionOrDefault(member),
	)
}

// GetPartitionBackend is a test helper.
func (s *Server) GetPartitionBackend() partition.Backend {
	return s.partitionBackend
}

func addSerfMetricsLabels(conf *serf.Config, wan bool, segment string, partition string, areaID string) {
	conf.MetricLabels = []metrics.Label{}

	networkLabel := metrics.Label{
		Name: "network",
	}
	if wan {
		networkLabel.Value = "wan"
	} else {
		networkLabel.Value = "lan"
	}
	conf.MetricLabels = append(conf.MetricLabels, networkLabel)

	if wan {
		if areaID != "" {
			// Add network area labels to wan network
			conf.MetricLabels = append(conf.MetricLabels, metrics.Label{
				Name:  "area",
				Value: areaID,
			})
		}
	} else {
		// Add additional labels to lan network
		conf.MetricLabels = append(conf.MetricLabels, []metrics.Label{
			{
				Name:  "segment",
				Value: segment,
			},
			{
				Name:  "partition",
				Value: partition,
			},
		}...)
	}
}

func (s *Server) updateReportingConfig(config ReloadableConfig) {
	reportingEnvVar := reporting.ParseReportingConfigEnvVar()
	// env var takes precedence
	if reportingEnvVar == nil {
		s.config.Reporting = config.Reporting
	} else {
		s.config.Reporting.License.Enabled = *reportingEnvVar
	}

	s.logger.Info("Reporting", "Enabled", s.config.Reporting.License.Enabled)

	// ensure we toggle reporting agent state on config change
	if s.reportingManager != nil {
		if s.config.Reporting.License.Enabled {
			s.reportingManager.StartReportingAgent()
		} else {
			s.reportingManager.StopReportingAgent()
		}
	}
}

func getEnterpriseReportingDeps(deps Deps) reporting.EntDeps {
	return reporting.EntDeps{LicenseManager: deps.EnterpriseDeps.LicenseManager}
}

func (s *Server) createDefaultPartition(ctx context.Context, b storage.Backend) error {
	readID := &pbresource.ID{
		Type:    pbtenancy.PartitionType,
		Name:    resource.DefaultPartitionName,
		Tenancy: resource.DefaultClusteredTenancy(),
	}

	read, err := b.Read(ctx, storage.StrongConsistency, readID)

	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("failed to read the %q partition: %v", resource.DefaultPartitionName, err)
	}
	if read == nil && errors.Is(err, storage.ErrNotFound) {
		apData, err := anypb.New(&pbtenancy.Partition{Description: "default partition"})
		if err != nil {
			return err
		}

		// create a default partition
		apID := &pbresource.ID{
			Type:    pbtenancy.PartitionType,
			Name:    resource.DefaultPartitionName,
			Tenancy: resource.DefaultClusteredTenancy(),
			Uid:     ulid.Make().String(),
		}

		_, err = b.WriteCAS(ctx, &pbresource.Resource{
			Id:         apID,
			Generation: ulid.Make().String(),
			Data:       apData,
			Metadata: map[string]string{
				"generated_at": time.Now().Format(time.RFC3339),
			},
		})

		if err != nil {
			return fmt.Errorf("failed to create the %q partition: %v", resource.DefaultPartitionName, err)
		}
	}
	s.logger.Info("Created", "partition", resource.DefaultPartitionName)

	return nil
}
