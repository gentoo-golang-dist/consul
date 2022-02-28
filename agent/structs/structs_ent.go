//go:build consulent
// +build consulent

package structs

import (
	"fmt"
	"hash"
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

// EnterpriseMeta contains common Consul Enterprise specific metadata
// about data stored in in Raft/FSM
//
// NOTES:
// * We rely on this struct being "comparable" in the agent/local state
//   Basically its used as a part of a struct that is used as a map key
//   and we do equality operations on it with ==. The compiler SHOULD
//   complain if incompatible fields are added but if it does, this is why.
type EnterpriseMeta struct {
	// Partition is the Consul Enterprise Admin Partition the data resides within - this is a layer of
	// isolation above namespaces.
	Partition string `json:",omitempty"`
	// Namespace is the Consul Enterprise Namespace the data resides within
	Namespace string `json:",omitempty"`
}

var (
	defaultEnterpriseMeta = &EnterpriseMeta{
		Partition: acl.DefaultPartitionName,
		Namespace: acl.DefaultNamespaceName,
	}

	wildcardEnterpriseMeta = &EnterpriseMeta{
		Namespace: WildcardSpecifier,
	}
)

func (m *EnterpriseMeta) String() string {
	return fmt.Sprintf("%s/%s", m.PartitionOrDefault(), m.NamespaceOrDefault())
}

func (m *EnterpriseMeta) ToEnterprisePolicyMeta() *acl.EnterprisePolicyMeta {
	if m == nil {
		return &acl.EnterprisePolicyMeta{}
	}
	return &acl.EnterprisePolicyMeta{
		Namespace: m.Namespace,
		Partition: m.Partition,
	}
}

func (m *EnterpriseMeta) estimateSize() int {
	return len(m.Namespace)
}

func (m *EnterpriseMeta) addToHash(hasher hash.Hash, ignoreDefault bool) {
	partition := m.PartitionOrDefault()
	ns := m.NamespaceOrDefault()

	// In some circumstances we don't want to include the default partition/namespace
	// in a hash. The one big one is when generating the names of service/check
	// registration files for on-disk persistence
	if !ignoreDefault || partition != acl.DefaultPartitionName {
		hasher.Write([]byte(partition))
	}
	if !ignoreDefault || ns != acl.DefaultNamespaceName {
		hasher.Write([]byte(ns))
	}
}

func (m *EnterpriseMeta) PartitionOrDefault() string {
	if m == nil || m.Partition == "" {
		return acl.DefaultPartitionName
	}

	return strings.ToLower(m.Partition)
}

func EqualPartitions(a, b string) bool {
	if IsDefaultPartition(a) && IsDefaultPartition(b) {
		return true
	}

	return strings.EqualFold(a, b)
}

func IsDefaultPartition(partition string) bool {
	return partition == "" || strings.EqualFold(partition, acl.DefaultPartitionName)
}

func PartitionOrDefault(partition string) string {
	if partition == "" {
		return acl.DefaultPartitionName
	}

	return strings.ToLower(partition)
}

func (m *EnterpriseMeta) PartitionOrEmpty() string {
	if m == nil || m.Partition == "" {
		return ""
	}

	return strings.ToLower(m.Partition)
}

func (m *EnterpriseMeta) InDefaultPartition() bool {
	return m.PartitionOrDefault() == acl.DefaultPartitionName
}

func (m *EnterpriseMeta) NamespaceOrDefault() string {
	if m == nil || m.Namespace == "" {
		return acl.DefaultNamespaceName
	}

	return strings.ToLower(m.Namespace)
}

func NamespaceOrDefault(namespace string) string {
	if namespace == "" {
		return acl.DefaultNamespaceName
	}

	return strings.ToLower(namespace)
}

func (m *EnterpriseMeta) NamespaceOrEmpty() string {
	if m == nil || m.Namespace == "" {
		return ""
	}

	return strings.ToLower(m.Namespace)
}

func (m *EnterpriseMeta) InDefaultNamespace() bool {
	return m.NamespaceOrDefault() == acl.DefaultNamespaceName
}

func (m *EnterpriseMeta) Merge(other *EnterpriseMeta) {
	if m == nil || other == nil {
		return
	}

	// overwrite the partition if its empty
	if m.Partition == "" {
		m.Partition = other.Partition
	}
	// overwrite the namespace if its empty
	if m.Namespace == "" {
		m.Namespace = other.Namespace
	}
}

func (m *EnterpriseMeta) MergeNoWildcard(other *EnterpriseMeta) {
	if m == nil || other == nil {
		return
	}

	// overwrite the partition if its empty and the new partition isn't the wildcard
	if m.Partition == "" && other.Partition != WildcardSpecifier {
		m.Partition = other.Partition
	}
	// overwrite the namespace if its empty and the new ns isn't the wildcard
	if m.Namespace == "" && other.Namespace != WildcardSpecifier {
		m.Namespace = other.Namespace
	}
}

func (m *EnterpriseMeta) Normalize() {
	if m == nil {
		return
	}

	if m.Partition == "" {
		m.Partition = acl.DefaultPartitionName
	} else {
		m.Partition = strings.ToLower(m.Partition)
	}

	if m.Namespace == "" {
		m.Namespace = acl.DefaultNamespaceName
	} else {
		m.Namespace = strings.ToLower(m.Namespace)
	}
}

func (m *EnterpriseMeta) Matches(other *EnterpriseMeta) bool {
	partition := m.PartitionOrDefault()
	ns := m.NamespaceOrDefault()

	otherPartition := other.PartitionOrDefault()
	// TODO(partitions): should we allow wildcards here?
	if partition == otherPartition || partition == WildcardSpecifier || otherPartition == WildcardSpecifier {
		otherNS := other.NamespaceOrDefault()
		if ns == otherNS || ns == WildcardSpecifier || otherNS == WildcardSpecifier {
			return true
		}
	}

	return false
}

func (m *EnterpriseMeta) IsSame(other *EnterpriseMeta) bool {
	return m.NamespaceOrDefault() == other.NamespaceOrDefault() &&
		m.PartitionOrDefault() == other.PartitionOrDefault()
}

func (m *EnterpriseMeta) LessThan(other *EnterpriseMeta) bool {
	if m.PartitionOrDefault() != other.PartitionOrDefault() {
		return m.PartitionOrDefault() < other.PartitionOrDefault()
	}
	return m.NamespaceOrDefault() < other.NamespaceOrDefault()
}

// WithWildcardNamespace returns a new EnterpriseMeta with
// the same partition, and with the namespace set to the wildcard namespace.
func (m *EnterpriseMeta) WithWildcardNamespace() *EnterpriseMeta {
	// TODO: using PartitionOrDefault here seems like it could be problematic
	// in some cases. Can we avoid yet another place where we set defaults and
	// instead use t.Partition directly?
	return WildcardEnterpriseMetaInPartition(m.PartitionOrDefault())
}

// UnsetPartition returns a new EnterpriseMeta with the partition set
// to the empty string. This is used for cases like forwarding RPCs to a remote
// datacenter where it's uncertain whether the remote server has knowledge of
// partitions and so should decide how to behave.
func (m *EnterpriseMeta) UnsetPartition() {
	m.Partition = ""
}

// TODO(partition): stop using this
func NewEnterpriseMetaInDefaultPartition(ns string) EnterpriseMeta {
	return NewEnterpriseMetaWithPartition(acl.DefaultPartitionName, ns)
}

func NewEnterpriseMetaWithPartition(partition, ns string) EnterpriseMeta {
	return EnterpriseMeta{Partition: partition, Namespace: ns}
}

func ReplicationEnterpriseMeta() *EnterpriseMeta {
	return wildcardEnterpriseMeta
}

// TODO(partition): stop using this
func WildcardEnterpriseMetaInDefaultPartition() *EnterpriseMeta {
	return wildcardEnterpriseMeta
}

// TODO(partition): remove and replace with NewEnterpriseMetaWithPartition(partition, wildcard)
func WildcardEnterpriseMetaInPartition(partition string) *EnterpriseMeta {
	return &EnterpriseMeta{
		Namespace: WildcardSpecifier,
		Partition: partition,
	}
}

// TODO(partition): stop using this
func DefaultEnterpriseMetaInDefaultPartition() *EnterpriseMeta {
	return defaultEnterpriseMeta
}

// TODO(partition): remove and replace with NewEnterpriseMetaWithPartition(partition, default)
func DefaultEnterpriseMetaInPartition(partition string) *EnterpriseMeta {
	return &EnterpriseMeta{
		Partition: partition,
		Namespace: acl.DefaultNamespaceName,
	}
}

// NodeEnterpriseMetaInPartition represents a namespace-less enterprise meta
// suitable for use for a node, which does not exist in a namespace.
func NodeEnterpriseMetaInPartition(partition string) *EnterpriseMeta {
	return &EnterpriseMeta{
		Partition: partition,
		Namespace: "",
	}
}

// TODO(partition): stop using this
func NodeEnterpriseMetaInDefaultPartition() *EnterpriseMeta {
	return NodeEnterpriseMetaInPartition(acl.DefaultPartitionName)
}

// FillAuthzContext is used to fill in bits of the ACL AuthorizerContext. This fills in values
// in an existing struct instead of allocating and returning a new one to avoid lots of extra allocations
// during ACL enforcement. It also will be easier to layer these up so that data that needs a Sentinel
// scope can define this Function on the type that embeds the EnterpriseMeta and in that implmentation it
// can ask the embedded EnterpriseMeta to fill in its own bits.
func (m *EnterpriseMeta) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = m.NamespaceOrDefault()
	ctx.Partition = m.PartitionOrDefault()
}

func (n *Node) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = WildcardSpecifier
	ctx.Partition = n.PartitionOrDefault()
}

func (n *NodeInfo) FillAuthzContext(ctx *acl.AuthorizerContext) {
	if ctx == nil {
		return
	}
	ctx.Namespace = WildcardSpecifier
	ctx.Partition = n.PartitionOrDefault()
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
func (r *RegisterRequest) GetEnterpriseMeta() *EnterpriseMeta {
	// Grab the first explicit namespace and partition field off of all of the
	// possible options.

	var entMeta EnterpriseMeta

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
	entMeta.Merge(defaultEnterpriseMeta)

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

func NodeNameString(node string, entMeta *EnterpriseMeta) string {
	return fmt.Sprintf("%s/%s", entMeta.PartitionOrDefault(), node)
}

// TODO: rename this function, it is used for more than ServiceID formatting
func ServiceIDString(id string, entMeta *EnterpriseMeta) string {
	return fmt.Sprintf("%s/%s/%s", entMeta.PartitionOrDefault(), entMeta.NamespaceOrDefault(), id)
}

// TODO: rename this function, it is used for more than ServiceID parsing
func ParseServiceIDString(input string) (string, *EnterpriseMeta) {
	parts := strings.SplitN(input, "/", 3)
	switch len(parts) {
	case 3:
		entMeta := NewEnterpriseMetaWithPartition(parts[0], parts[1])
		return parts[2], &entMeta
	case 2:
		entMeta := NewEnterpriseMetaWithPartition(acl.DefaultPartitionName, parts[0])
		return parts[1], &entMeta
	}
	return input, DefaultEnterpriseMetaInDefaultPartition()
}

func (sid ServiceID) String() string {
	return ServiceIDString(sid.ID, &sid.EnterpriseMeta)
}

func ServiceIDFromString(input string) ServiceID {
	id, meta := ParseServiceIDString(input)
	return ServiceID{
		ID:             id,
		EnterpriseMeta: *meta,
	}
}

func ParseServiceNameString(input string) (string, *EnterpriseMeta) {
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
		EnterpriseMeta: EnterpriseMeta{
			Partition: s.PartitionOrDefault(),
			Namespace: acl.DefaultNamespaceName,
		},
	}
}

type IndexedPartitionNames struct {
	Partitions []string
	QueryMeta
}
