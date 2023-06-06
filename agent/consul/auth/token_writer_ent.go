//go:build consulent
// +build consulent

package auth

import (
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
)

func (w *TokenWriter) enterpriseValidation(token, existing *structs.ACLToken) error {
	for _, id := range token.ServiceIdentities {
		if !structs.PartitionIsAllowedInDatacenter(token.EnterpriseMeta, id.Datacenters, w.PrimaryDatacenter) {
			return fmt.Errorf("Service identity %q is in a non-default partition, which is only supported in the primary datacenter", id.ServiceName)
		}
	}
	for _, id := range token.NodeIdentities {
		if !structs.PartitionIsAllowedInDatacenter(token.EnterpriseMeta, []string{id.Datacenter}, w.PrimaryDatacenter) {
			return fmt.Errorf("Service identity %q is in a non-default partition, which is only supported in the primary datacenter", id.NodeName)
		}
	}
	return w.Store.ACLTokenUpsertValidateEnterprise(token, existing)
}
