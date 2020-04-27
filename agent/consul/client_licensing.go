// +build consulent

package consul

import (
	"fmt"
	"math"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
)

const (
	scaleThreshold = 64
)

func (c *Client) FeatureCheck(feature license.Features, allowPrevious, emitLog bool) error {
	if c.licenseManager == nil {
		// everything is licensed for the first few seconds
		return nil
	}

	return c.licenseManager.FeatureCheck(feature, allowPrevious, emitLog)
}

func (c *Client) License() (*license.License, error) {
	if c.licenseManager == nil {
		return nil, fmt.Errorf("The license manager is not yet initialized")
	}
	return c.licenseManager.License()
}

func (c *Client) initLicensing() error {
	licenseConfig := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		IsServer:                false,
		ErrorFn:                 c.licenseError,
		PropagateFn:             nil,
	}

	mgr, err := licensemanager.NewLicenseManager(c.logger, &licenseConfig)
	if err == nil {
		c.licenseManager = mgr
		c.licenseUpdateCh = make(chan bool, 1)
	}
	return err
}

func (c *Client) startLicensing() {
	go c.licenseManager.Start(c.shutdownCh)
	go c.licenseMonitor()
	go c.licenseCheck()
	// prime the chan so it will go ahead and poll fairly soon for the initial license
	c.licenseUpdateCh <- true
}

func (c *Client) licenseStats() map[string]string {
	if lic, err := c.License(); err == nil && lic != nil {
		return lic.ToMap()
	}
	return nil
}

func (c *Client) pollLicense(logger hclog.Logger, lastSigned string) string {
	var args = structs.LicenseGetRequest{Datacenter: c.config.Datacenter}
	var rpcReply structs.StoredLicense

	if err := c.RPC("Operator.LicenseGetSigned", &args, &rpcReply); err != nil {
		logger.Error("Failed to retrieve the current license", "error", err)
		return lastSigned
	}

	if rpcReply.Signed != "" && rpcReply.Signed != lastSigned {
		_, err := c.licenseManager.SetLicense(rpcReply.Signed)
		if err != nil {
			logger.Error("Failed to set the current license", "error", err)
			return lastSigned
		}
		return rpcReply.Signed
	} else if rpcReply.Signed == "" && lastSigned != "" {
		_, err := c.licenseManager.ResetLicense()
		if err != nil {
			logger.Error("Failed to reset the license", "error", err)
			return lastSigned
		}
		return ""
	}
	return lastSigned
}

func (c *Client) calcScaledInterval(base, max time.Duration) time.Duration {
	nodes := len(c.LANMembers())
	scale := 1
	if nodes > scaleThreshold {
		scale = int(math.Ceil(float64(nodes) / float64(scaleThreshold)))
	}

	dur := lib.RandomStagger(base * time.Duration(scale))
	if dur > max {
		return max
	}
	return dur
}

func (c *Client) calcPollTime(min, max time.Duration) time.Duration {
	pollTime := min + lib.RandomStagger(max-min)

	// check if our license is going to expire before the random poll time
	// if so then we need to be a little more aggressive with the polling
	if lic, _ := c.License(); lic != nil {
		untilExp := time.Until(lic.ExpirationTime)
		if untilExp < pollTime {
			return lib.RandomStagger(untilExp)
		}
	}

	return pollTime
}

func (c *Client) licenseMonitor() {
	licenseLogger := c.logger.Named(logging.License)
	lastSigned := ""
	for {
		select {
		// 6-24h jitter unless the license would expire before that
		// in that case we get a little more aggressive and choose a
		// random interval between 0 - <license expiration>
		case <-time.After(c.calcPollTime(c.config.LicensePollBaseTime, c.config.LicensePollMaxTime)):
			lastSigned = c.pollLicense(licenseLogger, lastSigned)
		case <-c.licenseUpdateCh:
			select {
			// 0-1m jitter up until we have more nodes than scaleThreshold (64)
			//
			// linear increase from 1 min to 20 min on the interval the delay is randomly selected from between
			// 64 nodes and 1280 nodes, 20 mins for all larger clusters.
			//
			// Up until 1280 nodes this will average around 1 RPC per second in response to a license update
			// broadcast. It will be much lower in a normal steady state. Beyond 1280 nodes each doubling of
			// the nodes will double the number of RPCs per second.
			//
			// For a 5k node cluster this will still try to propagate the license within 20 minutes which
			// should average a little over 4 RPCs per second.
			//
			// 20 minutes was chosen as a max time because our temporary licenses last 30 minutes and the
			// goal was to ensure that the license propagated everywhere before the license could expire
			case <-time.After(c.calcScaledInterval(c.config.LicenseUpdateBaseTime, c.config.LicenseUpdateMaxTime)):
				lastSigned = c.pollLicense(licenseLogger, lastSigned)
			case <-c.shutdownCh:
				return
			}
		case <-c.shutdownCh:
			return
		}
	}
}

func (c *Client) licenseCheck() {
	for {
		select {
		case <-time.After(time.Minute):
			if c.config.Segment != "" {
				c.licenseManager.FeatureCheck(license.FeatureNetworkSegments, true, true)
			}
		case <-c.shutdownCh:
			return
		}
	}
}

func (c *Client) licenseError(lic *license.License, signedBlob string) {
	if c.config.Shutdown != nil {
		c.config.Shutdown()
	}

	c.Shutdown()
}
