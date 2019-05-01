// +build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/license"
	"github.com/hashicorp/serf/serf"
)

type EnterpriseClient struct {
	// Manages the Consul License
	licenseManager *license.LicenseManager

	// Channel for notify the license updater go routine that
	// it should poll for the new license soon rather than later
	// when it receive a serf user event
	licenseUpdateCh chan bool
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
	if event.Name == license.LicenseUpdateEvent {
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
