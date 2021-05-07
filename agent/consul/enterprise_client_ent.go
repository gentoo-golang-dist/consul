// +build consulent

package consul

import (
	"fmt"
	"sync/atomic"

	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/licensemanager"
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

func (c *Client) initEnterprise(deps Deps) error {
	if deps.LicenseManager == nil {
		return fmt.Errorf("deps does not include an initialized license manager")
	}

	c.licenseManager = deps.LicenseManager
	c.licenseUpdateCh = make(chan bool, 1)
	return nil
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

func (c *Client) DatacenterSupportsNamespaces() bool {
	if atomic.LoadInt32(&c.dcSupportsNamespaces) != 0 {
		return true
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
