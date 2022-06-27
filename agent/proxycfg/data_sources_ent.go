//go:build consulent
// +build consulent

package proxycfg

import (
	"context"

	"github.com/hashicorp/consul/agent/structs"
)

type DataSourcesEnterprise struct {
	// ExportingPartitions provides updates about the partitions in which services
	// that the given service consumes reside, on a notification channel.
	ExportingPartitions ExportingPartitions
}

// ExportingPartitions is the interface used to consume updates about the
// partitions in which services that the given service consumes reside.
type ExportingPartitions interface {
	Notify(ctx context.Context, req *structs.ServiceSpecificRequest, correlationID string, ch chan<- UpdateEvent) error
}
