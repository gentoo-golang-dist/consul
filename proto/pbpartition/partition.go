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
