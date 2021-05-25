// +build consulent

package autoconf

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib/retry"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing"
	licenseshared "github.com/hashicorp/go-licensing"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestAutoConfig_licenseMonitor_calcPollTime(t *testing.T) {
	now := time.Now()
	oneMinutePast := now.Add(-time.Minute)
	fiveInTheFuture := now.Add(5 * time.Minute)
	type testCase struct {
		expiration  time.Time
		min         time.Duration
		max         time.Duration
		expectedMin time.Duration
		expectedMax time.Duration
	}

	cases := map[string]testCase{
		// for this test case the license will already be expired
		// that should cause us to poll immediately
		"expired": {
			expiration:  oneMinutePast,
			min:         time.Minute,
			max:         5 * time.Minute,
			expectedMin: 0,
			expectedMax: 0,
		},
		"expires-before-min": {
			expiration:  fiveInTheFuture,
			min:         10 * time.Minute,
			max:         15 * time.Minute,
			expectedMin: 0,
			expectedMax: 5 * time.Minute,
		},
		"normal": {
			expiration:  fiveInTheFuture,
			min:         1 * time.Minute,
			max:         3 * time.Minute,
			expectedMin: 1 * time.Minute,
			expectedMax: 3 * time.Minute,
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			mlic := newMockLicenseManager(t)
			mlic.On("License").Return(&license.License{
				License: &licensing.License{
					ExpirationTime: tcase.expiration,
				},
			}, nil)

			ac := AutoConfig{
				acConfig: Config{
					EnterpriseConfig: EnterpriseConfig{
						LicenseManager: mlic,
					},
				},
			}

			actual := ac.calcPollTime(tcase.min, tcase.max, 1)
			require.LessOrEqual(t, int64(tcase.expectedMin), int64(actual))
			require.GreaterOrEqual(t, int64(tcase.expectedMax), int64(actual))
		})
	}
}

func TestAutoConfig_licenseMonitor_calcScaledInterval(t *testing.T) {
	const base = time.Minute
	const max = time.Hour

	type testCase struct {
		clusterSize int
		expectedMax time.Duration
	}

	cases := map[string]testCase{
		"1": {
			clusterSize: 1,
			expectedMax: base,
		},
		"16": {
			clusterSize: 16,
			expectedMax: base,
		},
		"scale-threshold": {
			clusterSize: scaleThreshold,
			expectedMax: base,
		},
		"1.5x-scale-threshold": {
			clusterSize: int(float64(scaleThreshold) * 1.5),
			expectedMax: base * 2,
		},
		"2x-scale-threshold": {
			clusterSize: scaleThreshold * 2,
			expectedMax: base * 2,
		},
		"500x-scale-threshold": {
			clusterSize: scaleThreshold * 500,
			// 10x the base would push us way past the max duration
			// so we want to ensure that its capped properly
			expectedMax: max,
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			actual := calcScaledInterval(base, max, tcase.clusterSize)
			require.GreaterOrEqual(t, int64(tcase.expectedMax), int64(actual))
		})
	}
}

func TestAutoConfig_LicenseRetrieval(t *testing.T) {
	mcfg := newMockedConfig(t)
	mcfg.loader.addConfigHCL(`
		datacenter = "primary"
		retry_join = ["198.18.0.1:1234", "198.18.0.2:3456"]
		ports {
			server = 8300
		}
		node_name = "test-node"
	`)

	mcfg.Config.EnterpriseConfig.LicenseWaiter = &retry.Waiter{MinFailures: 2, MaxWait: time.Millisecond}

	mcfg.tokens.On("AgentToken").Return("test").Times(0)
	mcfg.serverProvider.On("FindLANServer").Return(nil).Times(3)

	// fail to pull license from first node three times
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 8300},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Times(3).Return(fmt.Errorf("injected error"))

	// fail to pull license from first node twice
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(198, 18, 0, 2), Port: 8300},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Times(2).Return(fmt.Errorf("injected error"))

	// the third time the second node is used we allow it to succeed
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(198, 18, 0, 2), Port: 8300},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Once().Return(nil).Run(func(args mock.Arguments) {
		resp, ok := args.Get(5).(*structs.StoredLicense)
		require.True(t, ok)
		resp.Valid = true
		resp.Signed = "test-license"
	})

	ac, err := New(mcfg.Config)
	require.NoError(t, err)

	ctx := testutil.TestContext(t)

	lic, err := ac.RetrieveLicense(ctx)
	require.NoError(t, err)
	require.Equal(t, "test-license", lic)
}

func TestAutoConfig_LicenseRetrieval_ServerProvider(t *testing.T) {
	mcfg := newMockedConfig(t)
	mcfg.loader.addConfigHCL(`
		datacenter = "primary"
		retry_join = ["198.18.0.1:1234", "198.18.0.2:3456"]
		ports {
			server = 8300
		}
		node_name = "test-node"
	`)

	mcfg.Config.EnterpriseConfig.LicenseWaiter = &retry.Waiter{MinFailures: 2, MaxWait: time.Millisecond}

	mcfg.tokens.On("AgentToken").Return("test").Times(0)
	mcfg.serverProvider.On("FindLANServer").Return(&metadata.Server{
		Addr: &net.TCPAddr{IP: net.IPv4(10, 1, 2, 3), Port: 443},
	}).Once()

	// the third time the second node is used we allow it to succeed
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(10, 1, 2, 3), Port: 443},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Once().Return(nil).Run(func(args mock.Arguments) {
		resp, ok := args.Get(5).(*structs.StoredLicense)
		require.True(t, ok)
		resp.Valid = true
		resp.Signed = "test-license"
	})

	ac, err := New(mcfg.Config)
	require.NoError(t, err)

	ctx := testutil.TestContext(t)

	lic, err := ac.RetrieveLicense(ctx)
	require.NoError(t, err)
	require.Equal(t, "test-license", lic)
}

func TestAutoConfig_LicenseMonitor(t *testing.T) {
	// The goal of this test is to exercise the various code within
	// runLicenseMonitor and its supporting helper functions. The
	// flow we are attempting to coerce things into would look like
	// the following:
	//
	// 1. Create an AutoConfig
	// 2. Prime the license update chan with an event - no license id
	//    so we should poll immediately
	// 3. Execute the license monitor
	// 4. The license monitor sees the update chan event
	//    and accelerates the polling interval. We are going to
	//    configure the update base and max times so that this should
	//    happen within a couple of milliseconds.
	// 5. Polling for the license returns a new license that is extremely
	//    close to expiration (within a couple hundred milliseconds)
	// 6. Upon receiving the new license it sets it and then calculates
	//    a new polling time. That new polling time should be capped to
	//    within a couple hundred ms due to the license expiration approaching
	// 7. After some delay we poll for the license again. This will inject another
	//    update event with the a license id of foo.
	// 8. When handling the foo event we will have the current license return an
	//    ID of foo so that the event should be ignored. Here we will also
	//    spawn a go routine to cancel the context in 100ms which should
	//    be more than enough time to ensure that the event was ignored.
	//
	// In the end two pollings should have been done and all the code paths
	// should have been exercised.

	mcfg := newMockedConfig(t)
	mcfg.loader.addConfigHCL(`
		datacenter = "primary"
		retry_join = ["198.18.0.1", "198.18.0.2"]
		ports {
			server = 8300
		}
		node_name = "test-node"
	`)

	mcfg.Config.EnterpriseConfig.LicensePollBaseTime = 6 * time.Hour
	mcfg.Config.EnterpriseConfig.LicensePollMaxTime = 24 * time.Hour
	mcfg.Config.EnterpriseConfig.LicenseUpdateBaseTime = 1 * time.Millisecond
	mcfg.Config.EnterpriseConfig.LicenseUpdateMaxTime = 1 * time.Millisecond

	// create a context for running the license monitor within
	monitorCtx, cancel := context.WithCancel(testutil.TestContext(t))
	t.Cleanup(cancel)

	mcfg.tokens.On("AgentToken").Return("test").Times(0)
	mcfg.serverProvider.On("FindLANServer").Return(&metadata.Server{
		Addr: &net.TCPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 8300},
	}).Times(0)

	// first time this is called is when we are calculating the very first
	// polling time.
	mcfg.enterpriseConfig.licenseManager.On("License").Return(&license.License{
		License: &licenseshared.License{
			LicenseID:      "test-license-1",
			ExpirationTime: time.Now().Add(time.Hour),
		},
	}, nil).Once()

	// second invocation is in response to the event from the chan.
	mcfg.enterpriseConfig.licenseManager.On("License").Return(&license.License{
		License: &licenseshared.License{
			LicenseID:      "test-license-1",
			ExpirationTime: time.Now().Add(time.Hour),
		},
	}, nil).Once()

	// the first time we poll we should be successful
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 8300},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Once().Return(nil).Run(func(args mock.Arguments) {
		resp, ok := args.Get(5).(*structs.StoredLicense)
		require.True(t, ok)
		resp.Valid = true
		resp.Signed = "test-license-2"
	})

	// we then take that license and set it in the license manager
	mcfg.enterpriseConfig.licenseManager.On("SetLicense", "test-license-2").Return(nil, nil).Once()
	// however the license we just got is going to expire in 400ms!
	mcfg.enterpriseConfig.licenseManager.On("License").Return(&license.License{
		License: &licenseshared.License{
			LicenseID:      "test-license-2",
			ExpirationTime: time.Now().Add(400 * time.Millisecond),
		},
	}, nil).Once()

	// another RPC should be made very quickly to get a new license due to
	// the poll time being capped by the license expiration within calcPollTime
	mcfg.directRPC.On("RPC",
		"primary",
		"test-node",
		&net.TCPAddr{IP: net.IPv4(198, 18, 0, 1), Port: 8300},
		"Operator.LicenseGetSigned",
		&structs.LicenseGetRequest{
			QueryOptions: structs.QueryOptions{Token: "test"},
			Datacenter:   "primary",
		},
		&structs.StoredLicense{},
	).Once().Return(nil).Run(func(args mock.Arguments) {
		resp, ok := args.Get(5).(*structs.StoredLicense)
		require.True(t, ok)
		resp.Valid = true
		resp.Signed = "test-license-3"
	})

	// and again we set the new license.
	mcfg.enterpriseConfig.licenseManager.On("SetLicense", "test-license-3").Return(nil, nil).Once()
	// this time the license lives for a long time so it shouldn't cause an immediate
	// repolling.
	mcfg.enterpriseConfig.licenseManager.On("License").Return(&license.License{
		License: &licenseshared.License{
			LicenseID:      "test-license-3",
			ExpirationTime: time.Now().Add(365 * 24 * time.Hour),
		},
	}, nil).Run(func(_ mock.Arguments) {
		// send an event to the chan which would indicate that a new license with the same
		// id as the current license
		mcfg.enterpriseConfig.licenseUpdateCh <- "test-license-3"
	}).Once()

	mcfg.enterpriseConfig.licenseManager.On("License").Return(&license.License{
		License: &licenseshared.License{
			// as this has the same ID from the event we just sent nothing should
			// occur. We should not accelerate our polling interval.
			LicenseID:      "test-license-3",
			ExpirationTime: time.Now().Add(365 * 24 * time.Hour),
		},
	}, nil).Run(func(_ mock.Arguments) {
		// run a background go routine to cancel the context in 100ms. That should
		// be enough time to ensure that the event with the same license id as we
		// already have gets ignored.
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()
	})

	ac, err := New(mcfg.Config)
	require.NoError(t, err)

	// the license monitor expects that the config has already been loaded once
	require.NoError(t, ac.maybeLoadConfig())

	// prime the chan to force a more immediate license retrieval
	mcfg.enterpriseConfig.licenseUpdateCh <- ""

	// runs the license monitor in the foreground - all the necessary mock returns
	// should be setup to cause this not to block indefinitely
	require.NoError(t, ac.RunLicenseSync(hclog.WithContext(monitorCtx, testutil.Logger(t)), func() int { return 42 }))
}
