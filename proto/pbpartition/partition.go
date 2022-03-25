//go:build consulent
// +build consulent

package pbpartition

import (
	"time"

	"github.com/golang/protobuf/ptypes/timestamp"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
)

const (
	DefaultName  string = "default"
	WildcardName string = "*"
)

func (msg *Partition) IsActive() bool {
	if msg == nil || msg.DeletedAt == nil {
		return true
	}

	return structs.IsZeroProtoTime(msg.DeletedAt)
}

// TODO consider using mog for this
func (msg *Partition) ToAPI() *api.Partition {
	if msg == nil {
		return nil
	}
	var deletedAt *time.Time
	if msg.DeletedAt != nil && !structs.IsZeroProtoTime(msg.DeletedAt) {
		t := structs.TimeFromProto(msg.DeletedAt)
		deletedAt = &t
	}

	return &api.Partition{
		Name:        msg.Name,
		Description: msg.Description,
		DeletedAt:   deletedAt,
		CreateIndex: msg.CreateIndex,
		ModifyIndex: msg.ModifyIndex,
	}
}

// TODO consider using mog for this
func PartitionFromAPI(msg *api.Partition) *Partition {
	if msg == nil {
		return nil
	}

	var deletedAt *timestamp.Timestamp
	// The minimum protobuf timestamp is the Unix epoch rather than go's zero.
	if msg.DeletedAt != nil && *msg.DeletedAt != time.Unix(0, 0) {
		deletedAt = structs.TimeToProto(*msg.DeletedAt)
	}

	return &Partition{
		Name:        msg.Name,
		Description: msg.Description,
		DeletedAt:   deletedAt,
		CreateIndex: msg.CreateIndex,
		ModifyIndex: msg.ModifyIndex,
	}
}

// TODO consider using mog for this
func (msg *PartitionListResponse) ToAPI() []*api.Partition {
	partitions := make([]*api.Partition, len(msg.Partitions))
	for i, p := range msg.Partitions {
		partitions[i] = p.ToAPI()
	}
	return partitions
}

// TODO consider using mog for the next huge set of boilerplate functions.
func (msg *PartitionDeleteRequest) AllowStaleRead() bool {
	return false
}

func (msg *PartitionDeleteRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.WriteRequest == nil {
		return false, nil
	}
	return msg.WriteRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

func (msg *PartitionDeleteRequest) IsRead() bool {
	return false
}

func (msg *PartitionDeleteRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

func (msg *PartitionDeleteRequest) SetTokenSecret(s string) {
	msg.WriteRequest.SetTokenSecret(s)
}

func (msg *PartitionDeleteRequest) TokenSecret() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.TokenSecret()
}

func (msg *PartitionDeleteRequest) Token() string {
	if msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.Token
}

func (msg *PartitionReadRequest) IsRead() bool {
	return true
}

func (msg *PartitionReadRequest) AllowStaleRead() bool {
	return msg.ReadRequest.AllowStaleRead()
}

func (msg *PartitionReadRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.ReadRequest == nil {
		return false, nil
	}
	return msg.ReadRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

func (msg *PartitionReadRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

func (msg *PartitionReadRequest) SetTokenSecret(s string) {
	msg.ReadRequest.SetTokenSecret(s)
}

func (msg *PartitionReadRequest) TokenSecret() string {
	if msg == nil || msg.ReadRequest == nil {
		return ""
	}
	return msg.ReadRequest.TokenSecret()
}

func (msg *PartitionReadRequest) Token() string {
	if msg.ReadRequest == nil {
		return ""
	}
	return msg.ReadRequest.Token
}

func (msg *PartitionWriteRequest) AllowStaleRead() bool {
	return msg.WriteRequest.AllowStaleRead()
}

func (msg *PartitionWriteRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.WriteRequest == nil {
		return false, nil
	}
	return msg.WriteRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

func (msg *PartitionWriteRequest) IsRead() bool {
	return false
}

func (msg *PartitionWriteRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

func (msg *PartitionWriteRequest) SetTokenSecret(s string) {
	msg.WriteRequest.SetTokenSecret(s)
}

func (msg *PartitionWriteRequest) TokenSecret() string {
	if msg == nil || msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.TokenSecret()
}

func (msg *PartitionWriteRequest) Token() string {
	if msg.WriteRequest == nil {
		return ""
	}
	return msg.WriteRequest.Token
}

func (msg *PartitionListRequest) AllowStaleRead() bool {
	return false
}

func (msg *PartitionListRequest) HasTimedOut(start time.Time, rpcHoldTimeout time.Duration, a time.Duration, b time.Duration) (bool, error) {
	if msg == nil || msg.ReadRequest == nil {
		return false, nil
	}
	return msg.ReadRequest.HasTimedOut(start, rpcHoldTimeout, a, b)
}

func (msg *PartitionListRequest) IsRead() bool {
	return true
}

func (msg *PartitionListRequest) SetTokenSecret(s string) {
	msg.ReadRequest.SetTokenSecret(s)
}

func (msg *PartitionListRequest) TokenSecret() string {
	if msg == nil || msg.ReadRequest == nil {
		return ""
	}
	return msg.ReadRequest.TokenSecret()
}

func (msg *PartitionListRequest) RequestDatacenter() string {
	if msg == nil || msg.TargetDatacenter == nil {
		return ""
	}
	return msg.TargetDatacenter.GetDatacenter()
}

func (msg *PartitionListRequest) Token() string {
	if msg == nil || msg.ReadRequest == nil {
		return ""
	}
	return msg.ReadRequest.Token
}
