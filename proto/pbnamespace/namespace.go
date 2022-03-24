//go:build consulent
// +build consulent

package pbnamespace

import (
	"strings"
	"time"

	"github.com/golang/protobuf/ptypes/timestamp"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbpartition"
)

const (
	DefaultName  string = "default"
	WildcardName string = "*"
)

func (msg *Namespace) UnmarshalJSON(data []byte) error {
	type Alias Namespace
	aux := struct {
		DeletedAtSnake *time.Time `json:"deleted_at"`
		*Alias
	}{
		Alias: (*Alias)(msg),
	}

	if err := lib.UnmarshalJSON(data, &aux); err != nil {
		return err
	}

	// override with the snake case version when the canonical version is unset
	if msg.DeletedAt == nil && aux.DeletedAtSnake != nil {
		msg.DeletedAt = structs.TimeToProto(*aux.DeletedAtSnake)
	}
	return nil
}

func (msg *NamespaceACLConfig) UnmarshalJSON(data []byte) error {
	type Alias NamespaceACLConfig
	aux := struct {
		PolicyDefaultsSnake []pbacl.ACLLink `json:"policy_defaults"`
		RoleDefaultsSnake   []pbacl.ACLLink `json:"role_defaults"`
		*Alias
	}{
		Alias: (*Alias)(msg),
	}

	if err := lib.UnmarshalJSON(data, &aux); err != nil {
		return err
	}

	// override with the snake case versions when the canonical versions are unset
	if msg.PolicyDefaults == nil {
		for _, pd := range aux.PolicyDefaultsSnake {
			msg.PolicyDefaults = append(msg.PolicyDefaults, &pd)
		}
	}
	if msg.RoleDefaults == nil {
		for _, pd := range aux.RoleDefaultsSnake {
			msg.RoleDefaults = append(msg.RoleDefaults, &pd)
		}
	}
	return nil
}

func (msg *Namespace) IsActive() bool {
	if msg == nil || msg.DeletedAt == nil {
		return true
	}

	// The minimum protobuf timestamp is the Unix epoch rather than go's zero.
	return structs.IsZeroProtoTime(msg.DeletedAt)
}

func (msg *Namespace) PartitionOrDefault() string {
	if msg == nil || msg.Partition == "" {
		return pbpartition.DefaultName
	}

	return strings.ToLower(msg.Partition)
}

func (msg *NamespaceDeletionStatus) PartitionOrDefault() string {
	if msg == nil || msg.Partition == "" {
		return pbpartition.DefaultName
	}

	return strings.ToLower(msg.Partition)
}

// TODO the rest of the file is boilerplate. Consider using mog for it.

// AllowStaleRead implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) AllowStaleRead() bool {
	return false
}

// HasTimedOut implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.WriteRequest == nil {
		return false, nil
	}
	return msg.WriteRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

// IsRead implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) IsRead() bool {
	return false
}

// RequestDatacenter implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

// SetTokenSecret implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) SetTokenSecret(s string) {
	msg.WriteRequest.SetTokenSecret(s)
}

// TokenSecret implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) TokenSecret() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.TokenSecret()
}

// Token implements structs.RPCInfo
func (msg *NamespaceDeleteRequest) Token() string {
	if msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.Token
}

// IsRead implements structs.RPCInfo
func (msg *NamespaceReadRequest) IsRead() bool {
	return true
}

// AllowStaleRead implements structs.RPCInfo
func (msg *NamespaceReadRequest) AllowStaleRead() bool {
	return false
}

// HasTimedOut implements structs.RPCInfo
func (msg *NamespaceReadRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.QueryOptions == nil {
		return false, nil
	}
	return msg.QueryOptions.HasTimedOut(start, rpcHoldTimeout, a, b)
}

// RequestDatacenter implements structs.RPCInfo
func (msg *NamespaceReadRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

// SetTokenSecret implements structs.RPCInfo
func (msg *NamespaceReadRequest) SetTokenSecret(s string) {
	msg.QueryOptions.SetTokenSecret(s)
}

// TokenSecret implements structs.RPCInfo
func (msg *NamespaceReadRequest) TokenSecret() string {
	if msg == nil || msg.QueryOptions == nil {
		return ""
	}
	return msg.QueryOptions.TokenSecret()
}

// Token implements structs.RPCInfo
func (msg *NamespaceReadRequest) Token() string {
	if msg.QueryOptions == nil {
		return ""
	}
	return msg.QueryOptions.Token
}

// AllowStaleRead implements structs.RPCInfo
func (msg *NamespaceWriteRequest) AllowStaleRead() bool {
	return msg.WriteRequest.AllowStaleRead()
}

// HasTimedOut implements structs.RPCInfo
func (msg *NamespaceWriteRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.WriteRequest == nil {
		return false, nil
	}
	return msg.WriteRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

// IsRead implements structs.RPCInfo
func (msg *NamespaceWriteRequest) IsRead() bool {
	return false
}

// RequestDatacenter implements structs.RPCInfo
func (msg *NamespaceWriteRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

// SetTokenSecret implements structs.RPCInfo
func (msg *NamespaceWriteRequest) SetTokenSecret(s string) {
	msg.WriteRequest.SetTokenSecret(s)
}

// TokenSecret implements structs.RPCInfo
func (msg *NamespaceWriteRequest) TokenSecret() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.TokenSecret()
}

// Token implements structs.RPCInfo
func (msg *NamespaceWriteRequest) Token() string {
	if msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.Token
}

// AllowStaleRead implements structs.RPCInfo
func (msg *NamespaceListRequest) AllowStaleRead() bool {
	return false
}

// HasTimedOut implements structs.RPCInfo
func (msg *NamespaceListRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.QueryOptions == nil {
		return false, nil
	}
	return msg.QueryOptions.HasTimedOut(start, rpcHoldTimeout, a, b)
}

// IsRead implements structs.RPCInfo
func (msg *NamespaceListRequest) IsRead() bool {
	return true
}

// SetTokenSecret implements structs.RPCInfo
func (msg *NamespaceListRequest) SetTokenSecret(s string) {
	msg.QueryOptions.SetTokenSecret(s)
}

// TokenSecret implements structs.RPCInfo
func (msg *NamespaceListRequest) TokenSecret() string {
	if msg == nil || msg.QueryOptions == nil {
		return ""
	}
	return msg.QueryOptions.TokenSecret()
}

// RequestDatacenter implements structs.RPCInfo
func (msg *NamespaceListRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

// Token implements structs.RPCInfo
func (msg *NamespaceListRequest) Token() string {
	if msg == nil || msg.QueryOptions == nil {
		return ""
	}
	return msg.QueryOptions.Token
}

// AllowStaleRead implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) AllowStaleRead() bool {
	return false
}

// HasTimedOut implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.WriteRequest == nil {
		return false, nil
	}
	return msg.WriteRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

// IsRead implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) IsRead() bool {
	return true
}

// SetTokenSecret implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) SetTokenSecret(s string) {
	msg.WriteRequest.SetTokenSecret(s)
}

// TokenSecret implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) TokenSecret() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.TokenSecret()
}

// RequestDatacenter implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

// Token implements structs.RPCInfo
func (msg *NamespaceDeletionStatusUpdate) Token() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.Token
}

// GetToken is required to implement blockingQueryOptions
func (msg *NamespaceListRequest) GetToken() string {
	if msg == nil || msg.QueryOptions == nil {
		return ""
	}

	return msg.QueryOptions.GetToken()
}

// GetMinQueryIndex is required to implement blockingQueryOptions
func (msg *NamespaceListRequest) GetMinQueryIndex() uint64 {
	if msg == nil || msg.QueryOptions == nil {
		return 0
	}

	return msg.QueryOptions.GetMinQueryIndex()
}

// GetMaxQueryTime is required to implement blockingQueryOptions
func (msg *NamespaceListRequest) GetMaxQueryTime() (time.Duration, error) {
	if msg == nil || msg.QueryOptions == nil {
		return 0, nil
	}

	return structs.DurationFromProto(msg.QueryOptions.GetMaxQueryTime()), nil
}

// GetRequireConsistent is required to implement blockingQueryOptions
func (msg *NamespaceListRequest) GetRequireConsistent() bool {
	if msg == nil || msg.QueryOptions == nil {
		return false
	}
	return msg.QueryOptions.RequireConsistent
}

// GetToken is required to implement blockingQueryOptions
func (msg *NamespaceReadRequest) GetToken() string {
	if msg == nil || msg.QueryOptions == nil {
		return ""
	}

	return msg.QueryOptions.GetToken()
}

// GetMinQueryIndex is required to implement blockingQueryOptions
func (msg *NamespaceReadRequest) GetMinQueryIndex() uint64 {
	if msg == nil || msg.QueryOptions == nil {
		return 0
	}

	return msg.QueryOptions.GetMinQueryIndex()
}

// GetMaxQueryTime is required to implement blockingQueryOptions
func (msg *NamespaceReadRequest) GetMaxQueryTime() (time.Duration, error) {
	if msg == nil || msg.QueryOptions == nil {
		return 0, nil
	}

	return structs.DurationFromProto(msg.QueryOptions.GetMaxQueryTime()), nil
}

// GetRequireConsistent is required to implement blockingQueryOptions
func (msg *NamespaceReadRequest) GetRequireConsistent() bool {
	if msg == nil || msg.QueryOptions == nil {
		return false
	}
	return msg.QueryOptions.RequireConsistent
}

// SetLastContact is required to implement blockingQueryResponseMeta
func (msg *NamespaceResponse) SetLastContact(d time.Duration) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetLastContact(d)
}

// SetKnownLeader is required to implement blockingQueryResponseMeta
func (msg *NamespaceResponse) SetKnownLeader(b bool) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetKnownLeader(b)
}

// GetIndex is required to implement blockingQueryResponseMeta
func (msg *NamespaceResponse) GetIndex() uint64 {
	if msg == nil || msg.QueryMeta == nil {
		return 0
	}
	return msg.QueryMeta.GetIndex()
}

// SetIndex is required to implement blockingQueryResponseMeta
func (msg *NamespaceResponse) SetIndex(i uint64) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetIndex(i)
}

// SetResultsFilteredByACLs is required to implement blockingQueryResponseMeta
func (msg *NamespaceResponse) SetResultsFilteredByACLs(b bool) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetResultsFilteredByACLs(b)
}

// SetLastContact is required to implement blockingQueryResponseMeta
func (msg *NamespacesResponse) SetLastContact(d time.Duration) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetLastContact(d)
}

// SetKnownLeader is required to implement blockingQueryResponseMeta
func (msg *NamespacesResponse) SetKnownLeader(b bool) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetKnownLeader(b)
}

// GetIndex is required to implement blockingQueryResponseMeta
func (msg *NamespacesResponse) GetIndex() uint64 {
	if msg == nil || msg.QueryMeta == nil {
		return 0
	}
	return msg.QueryMeta.GetIndex()
}

// SetIndex is required to implement blockingQueryResponseMeta
func (msg *NamespacesResponse) SetIndex(i uint64) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetIndex(i)
}

// SetResultsFilteredByACLs is required to implement blockingQueryResponseMeta
func (msg *NamespacesResponse) SetResultsFilteredByACLs(b bool) {
	if msg == nil || msg.QueryMeta == nil {
		return
	}
	msg.QueryMeta.SetResultsFilteredByACLs(b)
}

func (n *Namespace) ToAPI() *api.Namespace {
	var deletedAt *time.Time
	if n.DeletedAt != nil {
		d := structs.TimeFromProto(n.DeletedAt)
		deletedAt = &d
	}
	return &api.Namespace{
		Name:        n.Name,
		Description: n.Description,
		ACLs:        n.ACLs.ToAPI(),
		Meta:        n.Meta,
		DeletedAt:   deletedAt,
		Partition:   n.Partition,
		CreateIndex: n.CreateIndex,
		ModifyIndex: n.ModifyIndex,
	}
}

func (n *NamespaceACLConfig) ToAPI() *api.NamespaceACLConfig {
	if n == nil {
		return nil
	}

	var policyDefaults []api.ACLLink
	var roleDefaults []api.ACLLink

	if n.PolicyDefaults != nil {
		for _, a := range n.PolicyDefaults {
			policyDefaults = append(policyDefaults, a.ToAPI())
		}
	}

	if n.RoleDefaults != nil {
		for _, a := range n.RoleDefaults {
			roleDefaults = append(roleDefaults, a.ToAPI())
		}
	}

	return &api.NamespaceACLConfig{
		PolicyDefaults: policyDefaults,
		RoleDefaults:   roleDefaults,
	}
}

func NamespaceFromAPI(n *api.Namespace) *Namespace {
	var deletedAt *timestamp.Timestamp
	if n.DeletedAt != nil {
		deletedAt = structs.TimeToProto(*n.DeletedAt)
	}
	return &Namespace{
		Name:        n.Name,
		Description: n.Description,
		ACLs:        ACLConfigFromAPI(n.ACLs),
		Meta:        n.Meta,
		DeletedAt:   deletedAt,
		Partition:   n.Partition,
		CreateIndex: n.CreateIndex,
		ModifyIndex: n.ModifyIndex,
	}
}

func ACLConfigFromAPI(n *api.NamespaceACLConfig) *NamespaceACLConfig {
	if n == nil {
		return nil
	}

	var policyDefaults []*pbacl.ACLLink
	var roleDefaults []*pbacl.ACLLink

	if n.PolicyDefaults != nil {
		for _, a := range n.PolicyDefaults {
			policyDefaults = append(policyDefaults, pbacl.ACLLinkFromAPI(a))
		}
	}

	if n.RoleDefaults != nil {
		for _, a := range n.RoleDefaults {
			roleDefaults = append(roleDefaults, pbacl.ACLLinkFromAPI(a))
		}
	}

	return &NamespaceACLConfig{
		PolicyDefaults: policyDefaults,
		RoleDefaults:   roleDefaults,
	}
}
