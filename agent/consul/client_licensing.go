//go:build consulent
// +build consulent

package consul

import (
	"github.com/hashicorp/consul-licensing/license"
)

// NotifyLicenseUpdate is needed to satisfy being an Agent.delegate. For clients
// though we can ignore the license updates.
func (c *Client) NotifyLicenseUpdate() {
	return
}

// LicenseCheck is needed to satisfy being an Agent.delegate. For clients
// we just need to periodically check if network segments are licensed. If
// they are not, there isn't much we should do about it before the termination
// time though as it would break the cluster.
func (c *Client) LicenseCheck() {
	if c.config.Segment != "" {
		c.licenseManager.FeatureCheck(license.FeatureNetworkSegments, false, true)
	}
}
