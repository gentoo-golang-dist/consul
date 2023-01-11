//go:build consulent
// +build consulent

package autoconf

import (
	"fmt"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/lib/retry"
)

const (
	defaultLicensePollBaseTime   = 6 * time.Hour
	defaultLicensePollMaxTime    = 24 * time.Hour
	defaultLicenseUpdateBaseTime = time.Minute
	defaultLicenseUpdateMaxTime  = 20 * time.Minute
)

// LicenseManager is an interface that looks similar to
// the LicenseManager type from the agent/licensemanager
// package. For auto-conf purposes we just need a way
// to update the license.
type LicenseManager interface {
	SetLicense(string) (*license.License, error)
	License() (*license.License, error)
}

type EnterpriseConfig struct {
	// LicenseManager is the Consul Enterprise License Manager or
	// something that looks like it enough.
	LicenseManager LicenseManager

	// LicenseUpdateCh is the chan to select on to get an indication
	// that we should poll for a new license sooner rather than later.
	LicenseUpdateCh <-chan string

	// LicenseWaiter is used during retrieval of the initial license.
	// When around of requests fails we will wait and eventually make
	// another round of requests (1 round is trying the RPC once against
	// each configured server addr). The waiting implements some backoff
	// to prevent from retrying these RPCs too often. This field is not
	//  required and if left unset a waiter will be used that has a max
	//  wait duration of 5 minutes and a randomized jitter of 25% of the
	// wait time. Setting this is mainly useful for testing purposes to
	// allow testing out the retrying functionality without having the
	// test take minutes/hours to complete.
	LicenseWaiter *retry.Waiter

	// LicensePollBaseTime is the base interval for clients to poll servers for updated
	// licenses. This durattion will be scaled as the number of members in the cluster increases
	LicensePollBaseTime time.Duration
	// LicensePollMaxtime is the max time that clients will poll the servers to check for
	// an updated license
	LicensePollMaxTime time.Duration

	// LicenseUpdateJitterBase is the duration used for calculating the random jitter to wait
	// after a license update event is received before pulling down the new license from the
	// servers
	LicenseUpdateBaseTime time.Duration
	// LicenseUpdateJitterMax is the max time to wait after receiving a license update event
	// before the new license is pulled down from the servers
	LicenseUpdateMaxTime time.Duration
}

// finalize is a noop for OSS
func (c *EnterpriseConfig) validateAndFinalize() error {
	if c.LicenseManager == nil {
		return fmt.Errorf("a license manager must be provided in the AutoConfig config")
	}

	if c.LicensePollBaseTime == 0 {
		c.LicensePollBaseTime = defaultLicensePollBaseTime
	}
	if c.LicensePollMaxTime == 0 {
		c.LicensePollMaxTime = defaultLicensePollMaxTime
	}
	if c.LicenseUpdateBaseTime == 0 {
		c.LicenseUpdateBaseTime = defaultLicenseUpdateBaseTime
	}
	if c.LicenseUpdateMaxTime == 0 {
		c.LicenseUpdateMaxTime = defaultLicenseUpdateMaxTime
	}

	if c.LicenseWaiter == nil {
		c.LicenseWaiter = &retry.Waiter{
			MinFailures: 1,
			MaxWait:     30 * time.Second,
			Jitter:      retry.NewJitter(25),
		}
	}

	return nil
}
