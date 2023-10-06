//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sentinel"
)

// Enterprise-only
const (
	// LicenseRequestType still needs to be defined so that we can do in place upgrades and process snapshots
	LicenseRequestType                 = 64
	NamespaceWriteRequestType          = 65
	NamespaceDeleteRequestType         = 66
	NamespaceDeletionStatusRequestType = 67
	// LicenseDeleteRequestType still needs to be defined so that we can do replacement upgrades where
	// the old and new servers exist at the same time.
	LicenseDeleteRequestType   = 68
	PartitionWriteRequestType  = 69
	PartitionDeleteRequestType = 70
)

var requestTypeEnterpriseStrings = map[MessageType]string{
	NamespaceWriteRequestType:          "Namespace",
	NamespaceDeleteRequestType:         "NamespaceDelete",
	NamespaceDeletionStatusRequestType: "NamespaceDeletionStatus",
	PartitionWriteRequestType:          "Partition",
	PartitionDeleteRequestType:         "PartitionDelete",
}

// TODO(partition): stop using this
func NewEnterpriseMetaInDefaultPartition(ns string) acl.EnterpriseMeta {
	return acl.NewEnterpriseMetaWithPartition(acl.DefaultPartitionName, ns)
}

func ReplicationEnterpriseMeta() *acl.EnterpriseMeta {
	return acl.WildcardEnterpriseMeta()
}

// TODO(partition): stop using this
func WildcardEnterpriseMetaInDefaultPartition() *acl.EnterpriseMeta {
	return acl.WildcardEnterpriseMeta()
}

// TODO(partition): remove and replace with NewEnterpriseMetaWithPartition(partition, wildcard)
func WildcardEnterpriseMetaInPartition(partition string) *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Namespace: WildcardSpecifier,
		Partition: partition,
	}
}

// TODO(partition): stop using this
func DefaultEnterpriseMetaInDefaultPartition() *acl.EnterpriseMeta {
	return acl.DefaultEnterpriseMeta()
}

// TODO(partition): remove and replace with NewEnterpriseMetaWithPartition(partition, default)
func DefaultEnterpriseMetaInPartition(partition string) *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Partition: partition,
		Namespace: acl.DefaultNamespaceName,
	}
}

// NodeEnterpriseMetaInPartition represents a namespace-less enterprise meta
// suitable for use for a node, which does not exist in a namespace.
func NodeEnterpriseMetaInPartition(partition string) *acl.EnterpriseMeta {
	return &acl.EnterpriseMeta{
		Partition: partition,
		Namespace: "",
	}
}

// TODO(partition): stop using this
func NodeEnterpriseMetaInDefaultPartition() *acl.EnterpriseMeta {
	return NodeEnterpriseMetaInPartition(acl.DefaultPartitionName)
}

func (n *Node) OverridePartition(partition string) {
	n.Partition = partition
}

func (n *Node) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = WildcardSpecifier
	ctx.Partition = n.PartitionOrDefault()
	ctx.Peer = n.PeerName
}

func (n *NodeInfo) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = WildcardSpecifier
	ctx.Partition = n.PartitionOrDefault()
	ctx.Peer = n.PeerName
}

func (c *Coordinate) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = WildcardSpecifier
	ctx.Partition = c.PartitionOrDefault()
}

func (d *DirEntry) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeKVUpsert(d.Key, d.Value, d.Flags)
	}
	d.EnterpriseMeta.FillAuthzContext(ctx)
}

func (r *RegisterRequest) FillAuthzContext(ctx *acl.AuthorizerContext) {
	node := &api.Node{
		ID:              string(r.ID),
		Node:            r.Node,
		Address:         r.Address,
		Datacenter:      r.Datacenter,
		TaggedAddresses: r.TaggedAddresses,
		Meta:            r.NodeMeta,
		Partition:       r.PartitionOrDefault(),
	}
	r.EnterpriseMeta.FillAuthzContext(ctx)

	var service *api.AgentService
	if r.Service != nil {
		service = &api.AgentService{
			ID:                r.Service.ID,
			Service:           r.Service.Service,
			Tags:              r.Service.Tags,
			Meta:              r.Service.Meta,
			Address:           r.Service.Address,
			Port:              r.Service.Port,
			EnableTagOverride: r.Service.EnableTagOverride,
			Namespace:         r.NamespaceOrDefault(),
			Partition:         r.PartitionOrDefault(),
		}

		r.Service.FillAuthzContext(ctx)
	} else if r.Check != nil {
		r.Check.FillAuthzContext(ctx)
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeCatalogUpsert(node, service)
	}
}

// TODO(partitions): update for partitions when supporting catalog indexing by partition
func (r *RegisterRequest) GetEnterpriseMeta() *acl.EnterpriseMeta {
	// Grab the first explicit namespace and partition field off of all of the
	// possible options.

	var entMeta acl.EnterpriseMeta

	// service meta takes precedence
	if r.Service != nil {
		entMeta.Merge(&r.Service.EnterpriseMeta)
	}

	// then check meta
	if r.Check != nil {
		entMeta.Merge(&r.Check.EnterpriseMeta)
	}

	for _, chk := range r.Checks {
		entMeta.Merge(&chk.EnterpriseMeta)
	}

	// then the overall request meta
	entMeta.Merge(&r.EnterpriseMeta)

	// lastly fill in the overall defaults
	entMeta.Merge(acl.DefaultEnterpriseMeta())

	// TODO(partitions): unit test this a lot

	return &entMeta
}

func (op *TxnNodeOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	node := op.Node

	// fill in the partition
	node.FillAuthzContext(ctx)

	n := &api.Node{
		Node:            node.Node,
		ID:              string(node.ID),
		Address:         node.Address,
		Datacenter:      node.Datacenter,
		TaggedAddresses: node.TaggedAddresses,
		Meta:            node.Meta,
		Partition:       node.PartitionOrDefault(),
	}

	ctx.Scope = func() map[string]interface{} {
		return sentinel.ScopeCatalogUpsert(n, nil)
	}
}

func (op *TxnServiceOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	service := op.Service

	// fill in the namespace and partition
	service.FillAuthzContext(ctx)

	// Sentinel doesn't apply to deletes, only creates/updates, so we don't need the scopeFn.
	if op.Verb != api.ServiceDelete && op.Verb != api.ServiceDeleteCAS {
		n := &api.Node{Node: op.Node}
		svc := &api.AgentService{
			ID:                service.ID,
			Service:           service.Service,
			Tags:              service.Tags,
			Meta:              service.Meta,
			Address:           service.Address,
			Port:              service.Port,
			EnableTagOverride: service.EnableTagOverride,
			Namespace:         service.NamespaceOrDefault(),
			Partition:         service.PartitionOrDefault(),
		}

		ctx.Scope = func() map[string]interface{} {
			return sentinel.ScopeCatalogUpsert(n, svc)
		}
	}
}

func (op *TxnCheckOp) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}

	// fill in the namespace and partition
	op.Check.FillAuthzContext(ctx)

	// Sentinel doesn't apply to deletes, only creates/updates, so we don't need the scopeFn.
	if op.Verb != api.CheckDelete && op.Verb != api.CheckDeleteCAS {
		n := &api.Node{Node: op.Check.Node}
		svc := &api.AgentService{
			ID:        op.Check.ServiceID,
			Service:   op.Check.ServiceID,
			Tags:      op.Check.ServiceTags,
			Namespace: op.Check.NamespaceOrDefault(),
			Partition: op.Check.PartitionOrDefault(),
		}
		ctx.Scope = func() map[string]interface{} {
			return sentinel.ScopeCatalogUpsert(n, svc)
		}
	}
}

// TODO(acl-enterprise-meta) move

func NodeNameString(node string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("%s/%s", entMeta.PartitionOrDefault(), node)
}

// TODO(acl-enterprise-meta) move

// TODO: rename this function, it is used for more than ServiceID formatting
func ServiceIDString(id string, entMeta *acl.EnterpriseMeta) string {
	return fmt.Sprintf("%s/%s/%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), id)
}

// TODO(acl-enterprise-meta) move
// TODO: rename this function, it is used for more than ServiceID parsing
func ParseServiceIDString(input string) (string, *acl.EnterpriseMeta) {
	parts := strings.SplitN(input, "/", 3)
	switch len(parts) {
	case 3:
		entMeta := acl.NewEnterpriseMetaWithPartition(parts[0], parts[1])
		return parts[2], &entMeta
	case 2:
		entMeta := acl.NewEnterpriseMetaWithPartition(acl.DefaultPartitionName, parts[0])
		return parts[1], &entMeta
	}
	return input, DefaultEnterpriseMetaInDefaultPartition()
}

func (sid ServiceID) String() string {
	return ServiceIDString(sid.ID, &sid.EnterpriseMeta)
}

// TODO(acl-enterprise-meta) move
func ServiceIDFromString(input string) ServiceID {
	id, meta := ParseServiceIDString(input)
	return ServiceID{
		ID:             id,
		EnterpriseMeta: *meta,
	}
}

func ParseServiceNameString(input string) (string, *acl.EnterpriseMeta) {
	return ParseServiceIDString(input)
}

func (n ServiceName) String() string {
	return ServiceIDString(n.Name, &n.EnterpriseMeta)
}

func ServiceNameFromString(input string) ServiceName {
	name, meta := ParseServiceNameString(input)
	return ServiceName{
		Name:           name,
		EnterpriseMeta: *meta,
	}
}

// Less implements sort.Interface.
func (s ServiceList) Less(i, j int) bool {
	a, b := s[i], s[j]

	if !a.EnterpriseMeta.IsSame(&b.EnterpriseMeta) {
		return a.EnterpriseMeta.LessThan(&b.EnterpriseMeta)
	}

	return a.Name < b.Name
}

func (cid CheckID) String() string {
	return ServiceIDString(string(cid.ID), &cid.EnterpriseMeta)
}

func (hc *HealthCheck) Validate() error {
	if hc.ServiceID == "" && hc.ServiceName == "" && hc.EnterpriseMeta.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return fmt.Errorf("Node level check cannot be defined in a non-default namespace")
	}
	return nil
}

func (t *Intention) HasWildcardSource() bool {
	return t.SourceName == WildcardSpecifier && t.SourceNS == WildcardSpecifier
}

func (t *Intention) HasWildcardDestination() bool {
	return t.DestinationName == WildcardSpecifier && t.DestinationNS == WildcardSpecifier
}

func enterpriseRequestType(m MessageType) (string, bool) {
	s, ok := requestTypeEnterpriseStrings[m]
	return s, ok
}

// ValidateNamespaceMetadata validates a set of key/value pairs from the agent
// config for use on a Namespace.
func ValidateNamespaceMetadata(meta map[string]string, allowConsulPrefix bool) error {
	return validateMetadata(meta, allowConsulPrefix, nil)
}

func (s *ServiceNode) NodeIdentity() Identity {
	return Identity{
		ID: s.Node,
		EnterpriseMeta: acl.EnterpriseMeta{
			Partition: s.PartitionOrDefault(),
			Namespace: acl.DefaultNamespaceName,
		},
	}
}

type IndexedPartitionNames struct {
	Partitions []string
	QueryMeta
}

type EnterpriseServiceUsage struct {
	// A map of partition+namespace to number of unique services registered in that namespace
	PartitionNamespaceServices map[string]map[string]int

	// A map of partition+namespace to number of service instances registered in that namespace
	PartitionNamespaceServiceInstances map[string]map[string]int

	// A map of partition+namespace+kind to number of service-mesh instances registered in that namespace
	PartitionNamespaceConnectServiceInstances map[string]map[string]map[string]int

	// A map of partition+namespace to number of billable instances registered in that namespace
	PartitionNamespaceBillableServiceInstances map[string]map[string]int
}

// WithNormalizedUpstreams returns a deep copy of the NodeService with normalized
// upstream tenancy information. Whenever the provided upstreams have no
// partition or namespace set, they will inherit it from the node service.
func (ns *NodeService) WithNormalizedUpstreams() *NodeService {
	if ns == nil {
		return nil
	}
	var out *NodeService = ns.DeepCopy()
	if !ns.IsSidecarProxy() {
		return out
	}
	for i := range out.Proxy.Upstreams {
		us := &out.Proxy.Upstreams[i]
		if us.DestinationType == "" || us.DestinationType == UpstreamDestTypeService {
			if us.DestinationPeer != "" {
				// Peer services should not have their namespace overwritten.
				// Accessing a peer in another partition is not allowed, so we should default to the local partition.
				us.DestinationPartition = out.EnterpriseMeta.PartitionOrDefault()
			} else {
				if us.DestinationPartition == "" {
					us.DestinationPartition = out.EnterpriseMeta.PartitionOrDefault()
				}
				if us.DestinationNamespace == "" {
					us.DestinationNamespace = out.EnterpriseMeta.NamespaceOrDefault()
				}
			}
		}
	}
	return out
}
