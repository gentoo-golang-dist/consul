// +build consulent

package pbpartition

import "github.com/hashicorp/consul/api"

const (
	// TODO(partitions): update default
	DefaultName  string = ""
	WildcardName string = "*"
)

func (msg *AdminPartition) IsActive() bool {
	if msg == nil {
		return false
	}
	return msg.DeletedAt == nil || msg.DeletedAt.IsZero()
}

func (msg *AdminPartition) ToAPI() *api.AdminPartition {
	if msg == nil {
		return nil
	}

	return &api.AdminPartition{
		Name:        msg.Name,
		Description: msg.Description,
		DeletedAt:   msg.DeletedAt,
		CreateIndex: msg.CreateIndex,
		ModifyIndex: msg.ModifyIndex,
	}
}

func (msg *PartitionListResponse) ToAPI() api.AdminPartitions {
	partitions := api.AdminPartitions{
		Partitions: make([]*api.AdminPartition, len(msg.Partitions)),
	}
	for i, p := range msg.Partitions {
		partitions.Partitions[i] = p.ToAPI()
	}
	return partitions
}
