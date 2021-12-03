//go:build consulent
// +build consulent

package pbpartition

import "github.com/hashicorp/consul/api"

const (
	DefaultName  string = "default"
	WildcardName string = "*"
)

func (msg *Partition) IsActive() bool {
	if msg == nil {
		return false
	}
	return msg.DeletedAt == nil || msg.DeletedAt.IsZero()
}

func (msg *Partition) ToAPI() *api.Partition {
	if msg == nil {
		return nil
	}

	return &api.Partition{
		Name:        msg.Name,
		Description: msg.Description,
		DeletedAt:   msg.DeletedAt,
		CreateIndex: msg.CreateIndex,
		ModifyIndex: msg.ModifyIndex,
	}
}

func (msg *PartitionListResponse) ToAPI() []*api.Partition {
	partitions := make([]*api.Partition, len(msg.Partitions))
	for i, p := range msg.Partitions {
		partitions[i] = p.ToAPI()
	}
	return partitions
}
