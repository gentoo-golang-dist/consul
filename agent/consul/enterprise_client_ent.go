// +build consulent

package consul

import (
	"sync/atomic"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/serf/serf"
)

type EnterpriseClient struct {
	// Manages the Consul License
	licenseManager *licensemanager.LicenseManager

	// Channel for notify the license updater go routine that
	// it should poll for the new license soon rather than later
	// when it receive a serf user event
	licenseUpdateCh chan bool

	// dcSupportsNamespaces is used to determine whether we can
	// replicate namespaced data or not. All servers in the local
	// DC must be on a version of Consul enterprise supporting Namespaces
	// before this will get enabled.
	dcSupportsNamespaces int32
}

func (c *Client) initEnterprise() error {
	return c.initLicensing()
}

func (c *Client) startEnterprise() error {
	c.startLicensing()
	return nil
}

func (c *Client) handleEnterpriseUserEvents(event serf.UserEvent) bool {
	// just notify the license updater that it needs to fetch the new one
	if event.Name == licensemanager.LicenseUpdateEvent {
		select {
		case c.licenseUpdateCh <- true:
		default:
		}
		return true
	}
	return false
}

func (c *Client) enterpriseStats() map[string]map[string]string {
	var stats map[string]map[string]string

	lstats := c.licenseStats()
	if lstats != nil {
		stats = make(map[string]map[string]string)

		stats["license"] = lstats
	}

	return stats
}

func (c *Client) DatacenterSupportsNamespaces() bool {
	if atomic.LoadInt32(&c.dcSupportsNamespaces) != 0 {
		return true
	}

	// not licensed so don't attempt to do anything namespace related
	if c.FeatureCheck(license.FeatureNamespaces, false, false) != nil {
		return false
	}

	state := serversNamespaceState{
		supported: true,
		found:     false,
	}

	// check the servers in the local DC
	c.router.CheckServers(c.config.Datacenter, state.update)

	// Only enable this once we are licensed
	if state.supported && state.found {
		atomic.StoreInt32(&c.dcSupportsNamespaces, 1)
		return true
	}

	c.logger.Debug("namespaces are not enabled in the local dc")
	return false
}

func (c *Client) addEnterpriseSerfTags(tags map[string]string) {
	tags["ft_ns"] = "1"
}
