//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"

	"github.com/hashicorp/consul/acl"
)

func (b *peeringBackend) enterpriseCheckPartitions(partition string) error {
	// if partition is not default, check for license
	if !acl.IsDefaultPartition(partition) {
		return b.srv.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, true)
	}
	return nil
}
