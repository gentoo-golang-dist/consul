//go:build consulent
// +build consulent

package pbautoconf

import (
	"strings"

	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func (req *AutoConfigRequest) PartitionOrDefault() string {
	if req == nil || req.Partition == "" {
		return pbpartition.DefaultName
	}

	return strings.ToLower(req.Partition)
}
