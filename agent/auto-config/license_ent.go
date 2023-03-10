//go:build consulent
// +build consulent

package autoconf

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
)

const (
	scaleThreshold = 64
)

// RetrieveLicense is used to attempt license retrieval up until the context is
// cancelled or license retrieval succeeds.
func (ac *AutoConfig) RetrieveLicense(ctx context.Context) (string, error) {
	if err := ac.maybeLoadConfig(); err != nil {
		return "", err
	}

	return ac.getLicense(hclog.WithContext(ctx, ac.logger.Named(logging.License)))
}

// RunLicenseSync will execute a loop to periodically poll the servers in the local
// datacenter to retrieve their license.
func (ac *AutoConfig) RunLicenseSync(ctx context.Context, clusterSizeFn func() int) error {
	if clusterSizeFn == nil {
		return fmt.Errorf("clusterSizeFn cannot be nil")
	}

	// wrap the context with one that also has the logger
	logger := ac.logger.Named(logging.License)
	ctx = hclog.WithContext(ctx, logger)

	lastSigned := ""

	acceleratedPoll := false

	// 6-24h jitter unless the license would expire before that
	// in that case we get a little more aggressive and choose a
	// random interval between 0 - <license expiration>
	timer := time.NewTimer(ac.calcPollTime(ac.acConfig.LicensePollBaseTime, ac.acConfig.LicensePollMaxTime, clusterSizeFn()))
	for {
		select {
		case <-timer.C:
			lastSigned = ac.pollLicense(ctx, lastSigned)
			acceleratedPoll = false

			// 6-24h jitter unless the license would expire before that
			// in that case we get a little more aggressive and choose a
			// random interval between 0 - <license expiration>
			timer.Reset(ac.calcPollTime(ac.acConfig.LicensePollBaseTime, ac.acConfig.LicensePollMaxTime, clusterSizeFn()))
		case licenseID := <-ac.acConfig.LicenseUpdateCh:
			// When we receive a notification on the license update chan we reset the timer to something
			// which should probably be sooner than the existing calculated poll time
			//
			// The duration until the next poll here gets scaled with the cluster size. For each cluster
			// scale size we randomize the poll time between 0m and the upper limit.
			//
			// 1    -  64  nodes - up to 1m
			// 64   -  128 nodes - up to 2m
			// 129  -  192 nodes - up to 3m
			// 193  -  256 nodes - up to 4m
			// 257  -  320 nodes - up to 5m
			// ...
			// 1089 - 1152 nodes - up to 18m
			// 1153 - 1216 nodes - up to 19m
			// 1217 - 1280 nodes - up to 20m
			// 1280+ nodes       - up to 20m
			//
			// Up until 1280 nodes this will average around 1 RPC per second in response to a license update
			// broadcast. It will be much lower in a normal steady state. Beyond 1280 nodes each doubling of
			// the nodes will double the number of RPCs per second.
			//
			// For a 5k node cluster this will still try to propagate the license within 20 minutes which
			// should average a little over 4 RPCs per second.
			//
			// 20 minutes was chosen as a max time originally due to temporary client licenses only lasting 30m.
			// However with recent changes to first bump the temp license duration to 6h and now to remove temporary
			// licensing all together, it is unclear whether 20m should be kept. For the time being I think its okay
			// as its proven not too burdensome on customer clusters and it helps to get the license in sync to allow
			// feature utilization quicker.
			//
			// Having a timer reset be done as opposed to an other embedded select allows us to coalesce multiple
			// license update events coming from multiple servers. In order to do so we check if we already
			// have an accelerated poll timing set and if so then we just do nothing.
			if !acceleratedPoll {
				// in Consul 1.10 we start sending the license ID along with the notifications. With that information
				// we can better handle Consul server restarts to prevent accelerating our polling interval when their
				// license has not changed. For backwards compatibility we also handle the case where the license id
				// is not in the event payload. In that case we just assume that the license was actually changed and
				// we will acclerate our polling.
				lic, err := ac.acConfig.LicenseManager.License()
				if err != nil {
					logger.Error("error getting license from the manager", "error", err)
				}
				curId := ""
				if lic != nil {
					curId = lic.LicenseID
				}

				if licenseID == "" || curId != licenseID {
					logger.Debug("received license update event", "current-id", curId, "new-id", licenseID)
					timer.Reset(calcScaledInterval(ac.acConfig.LicenseUpdateBaseTime, ac.acConfig.LicensePollMaxTime, clusterSizeFn()))
					acceleratedPoll = true
				} else {
					logger.Debug("ignoring license update event", "current-id", curId, "new-id", licenseID)
				}
			} else {
				logger.Debug("received license update event - accelerated polling is already scheduled", "new-id", licenseID)
			}
		case <-ctx.Done():
			return nil
		}
	}
}

func (ac *AutoConfig) getLicense(ctx context.Context) (string, error) {
	logger := hclog.FromContext(ctx)

	ac.acConfig.LicenseWaiter.Reset()
	for {
		resp, err := ac.getLicenseOnce(ctx)
		switch {
		case err == nil && resp != "":
			return resp, nil
		case err != nil:
			logger.Error(err.Error())
		default:
			logger.Error("No error returned when fetching license from the servers but no response was either")
		}

		if err := ac.acConfig.LicenseWaiter.Wait(ctx); err != nil {
			logger.Info("interrupted during retrieval of license", "err", err)
			return "", err
		}
	}
}

func (ac *AutoConfig) getLicenseOnce(ctx context.Context) (string, error) {
	logger := hclog.FromContext(ctx)

	request := structs.LicenseGetRequest{
		QueryOptions: structs.QueryOptions{Token: ac.acConfig.Tokens.AgentToken()},
		Datacenter:   ac.config.Datacenter,
	}
	var resp structs.StoredLicense

	servers, err := ac.joinHosts()
	if err != nil {
		return "", err
	}

	for _, s := range servers {
		// try each IP to see if we can successfully make the request
		for _, addr := range ac.resolveHost(s) {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}

			logger.Debug("making Operator.LicenseGetSigned RPC", "addr", addr.String())
			err = ac.acConfig.DirectRPC.RPC(ac.config.Datacenter, ac.config.NodeName, &addr, "Operator.LicenseGetSigned", &request, &resp)
			if err != nil {
				logger.Error("Operator.LicenseGetSigned RPC failed", "addr", addr.String(), "error", err)
				continue
			}

			if resp.Valid {
				return resp.Signed, nil
			}
		}
	}
	return "", fmt.Errorf("No servers successfully responded to the license retrieval request")
}

func (ac *AutoConfig) pollLicense(ctx context.Context, lastSigned string) string {
	logger := hclog.FromContext(ctx)

	signed, err := ac.getLicenseOnce(ctx)
	if err != nil {
		logger.Error("failed to retrieve the current license", "error", err)
		return lastSigned
	}

	if signed != lastSigned {
		_, err := ac.acConfig.LicenseManager.SetLicense(signed)
		if err != nil {
			logger.Error("Failed to set the current license", "error", err)
			return lastSigned
		}
		return signed
	}

	return lastSigned
}

func (ac *AutoConfig) calcPollTime(min, max time.Duration, clusterSize int) time.Duration {
	pollTime := min + lib.RandomStagger(max-min)

	// check if our license is going to expire before the random poll time
	// if so then we need to be a little more aggressive with the polling
	if lic, _ := ac.acConfig.LicenseManager.License(); lic != nil {
		untilExp := time.Until(lic.ExpirationTime)
		if untilExp < 0 {
			// even though the license has expired we shouldn't enter a hot loop
			// and be constantly polling. Here we reuse the same logic as if the
			// license was just updated to greatly accelerate the polling interval.
			return calcScaledInterval(ac.acConfig.LicenseUpdateBaseTime, ac.acConfig.LicenseUpdateMaxTime, clusterSize)
		} else if untilExp < pollTime {
			return lib.RandomStagger(untilExp)
		}
	}

	return pollTime
}

func calcScaledInterval(base, max time.Duration, clusterSize int) time.Duration {
	scale := time.Duration(int(math.Ceil(float64(clusterSize) / float64(scaleThreshold))))

	dur := lib.RandomStagger(base * scale)
	if dur > max {
		return max
	}
	return dur
}
