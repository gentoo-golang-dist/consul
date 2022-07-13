//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"

	"github.com/hashicorp/consul/acl"
)

func (b *PeeringBackend) enterpriseCheckPartitions(partition string) error {
	// if partition is not default, check for license
	if !acl.IsDefaultPartition(partition) {
		return b.srv.licenseManager.FeatureCheck(license.FeatureAdminPartitions, false, true)
	}
	return nil
}

func (b *PeeringBackend) enterpriseCheckNamespaces(namespace string) error {
	// if namespace is not default, check for license
	if !acl.IsDefaultNamespace(namespace) {
		return b.srv.licenseManager.FeatureCheck(license.FeatureNamespaces, false, true)
	}
	return nil
}
