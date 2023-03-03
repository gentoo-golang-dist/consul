//go:build consulent
// +build consulent

package pbpeering

import (
	"strings"

	"github.com/hashicorp/consul/proto/private/pbpartition"
)

func (r *GenerateTokenRequest) PartitionOrDefault() string {
	if r == nil || r.Partition == "" {
		return pbpartition.DefaultName
	}
	return strings.ToLower(r.Partition)
}

func (p *Peering) PartitionOrDefault() string {
	if p == nil || p.Partition == "" {
		return pbpartition.DefaultName
	}
	return strings.ToLower(p.Partition)
}

func (ptb *PeeringTrustBundle) PartitionOrDefault() string {
	if ptb == nil || ptb.Partition == "" {
		return pbpartition.DefaultName
	}
	return strings.ToLower(ptb.Partition)
}
