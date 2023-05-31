//go:build consulent
// +build consulent

package consul

import (
	"fmt"
	"sync/atomic"

	"github.com/hashicorp/serf/serf"

	"github.com/hashicorp/consul/agent/consul/muxserf"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/version"
)

const (
	// licenseUpdateEvent is the string identifying a serf event
	// from the enterprise servers sent out when their license is
	// updated
	licenseUpdateEvent = "consul:license-update"
)

type EnterpriseClient struct {
	// Manages the Consul License
	licenseManager *licensemanager.LicenseManager

	// Channel for notifying auto-config that it should poll for
	// a new license sooner rather than later when it receives a
	// serf user event.
	licenseUpdateCh chan<- string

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
	c.licenseUpdateCh = deps.LicenseUpdateCh
	return nil
}

func enterpriseModifyClientSerfConfigLAN(config *Config, serfConf *serf.Config) {
	gossipPrefix := config.AgentPartition
	if version.IsFIPS() {
		gossipPrefix = "FIPS" + gossipPrefix
	}
	serfConf.MemberlistConfig.Label = muxserf.PartitionToGossipLabel(gossipPrefix)
}

func (c *Client) handleEnterpriseUserEvents(event serf.UserEvent) bool {
	// just notify the license updater that it needs to fetch the new one
	if event.Name == licenseUpdateEvent {
		select {
		case c.licenseUpdateCh <- string(event.Payload):
			c.logger.Info("received license update notification from a server", "license-id", string(event.Payload))
		default:
			c.logger.Debug("license update notification already being handled")
		}
		return true
	}
	return false
}

func (c *Client) DatacenterSupportsNamespaces() bool {
	if atomic.LoadInt32(&c.dcSupportsNamespaces) != 0 {
		return true
	}

	state := serversFeatureState{
		supported:   true,
		found:       false,
		featureName: "namespaces",
		featureFlag: gossipFeatureFlagNamespaces,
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
