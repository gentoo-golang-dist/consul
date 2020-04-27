// +build consulent
// +build consuldev

// Note: These tests require the ability to generate licenses in the binary and use the dev priv/pub key pair
// from the agent/licensemanager directory
package consul

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	licensing "github.com/hashicorp/go-licensing"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"

	"github.com/stretchr/testify/require"
)

var (
	testLicensePrivateKey ed25519.PrivateKey
)

func init() {
	testLicensePrivateKey, _ = base64.StdEncoding.DecodeString("ZSRKxXl0zdz8sD2LkP1ETSacC8mRqUOy1EsrJmhyxHg4p8AYp/kbqLd5Ws1z3p/62XIJA5msQeMVtnoAX5Sihw==")
}

type tHelper interface {
	Helper()
}

type licensePropagationT interface {
	Errorf(format string, args ...interface{})
	Log(args ...interface{})
	Logf(format string, args ...interface{})
	FailNow()
	tHelper
}

type licensedNode interface {
	License() (*license.License, error)
}

func getLicense(t require.TestingT, node licensedNode) *license.License {
	if h, ok := t.(tHelper); ok {
		h.Helper()
	}

	require.NotNil(t, node)
	lic, err := node.License()
	require.NoError(t, err)
	require.NotNil(t, lic)
	return lic
}

func checkLicense(t require.TestingT, node licensedNode, licenseID string) {
	if h, ok := t.(tHelper); ok {
		h.Helper()
	}

	require.Equal(t, licenseID, getLicense(t, node).LicenseID)
}

func waitForLicensePropagation(t licensePropagationT, cluster *testCluster, licenseID string) {
	t.Helper()

	require.NotNil(t, cluster)
	retry.Run(t, func(r *retry.R) {
		// check all the servers
		for _, srv := range cluster.Servers {
			checkLicense(r, srv, licenseID)
		}
	})

	retry.Run(t, func(r *retry.R) {
		for _, client := range cluster.Clients {
			checkLicense(r, client, licenseID)
		}
	})
}

func TestOperator_LicenseReset(t *testing.T) {
	// create the cluster
	cluster := newTestCluster(t, &testClusterConfig{
		Datacenter: "primary",
		Servers:    3,
		Clients:    1,
		ServerConf: func(c *Config) {
			c.Build = "1.8.0"
			c.LicenseUpdateRate = 10
			c.LicenseUpdateBurst = 100
		},
		ClientConf: func(c *Config) {
			c.Build = "1.8.0"
			// c.LicensePollBaseTime = 1 * time.Second
			// c.LicensePollMaxTime = 1 * time.Second
			c.LicenseUpdateBaseTime = 1 * time.Millisecond
			c.LicenseUpdateMaxTime = 1 * time.Millisecond
		},
	})

	now := time.Now()
	testLicense := licensing.License{
		LicenseID:      "consul-test-license-reset",
		CustomerID:     "consul-test",
		IssueTime:      now,
		StartTime:      now.Add(-5 * time.Second),
		ExpirationTime: now.Add(10 * time.Minute),
		InstallationID: "*",
		Product:        "consul",
		Flags: map[string]interface{}{
			"modules": []string{
				"global-visibility-routing-scale",
				"governance-policy",
			},
		},
	}

	// just use the first one, shouldn't matter who servers the RPCs first
	codec := cluster.ServerCodecs[0]

	signed, err := testLicense.SignedString(testLicensePrivateKey)
	require.NoError(t, err)

	// set the license
	applyReq := structs.LicensePutRequest{
		Datacenter: "primary",
		License:    signed,
	}
	var reply api.LicenseReply
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Operator.LicensePut", &applyReq, &reply))
	require.True(t, reply.Valid)
	require.NotNil(t, reply.License)
	require.Equal(t, "consul-test-license-reset", reply.License.LicenseID)
	require.Empty(t, reply.Warnings)

	// wait for license propagation
	waitForLicensePropagation(t, cluster, "consul-test-license-reset")

	// reset the license
	resetReq := structs.LicenseResetRequest{
		Datacenter: "primary",
	}

	reply = api.LicenseReply{}
	require.NoError(t, msgpackrpc.CallWithCodec(codec, "Operator.LicenseReset", &resetReq, &reply))
	require.True(t, reply.Valid)
	require.NotNil(t, reply.License)
	require.NotEqual(t, "consul-test-license-reset", reply.License.LicenseID)
	require.Empty(t, reply.Warnings)

	// ensure that all of the nodes pick up the license reset
	retry.Run(t, func(r *retry.R) {
		// check all the servers
		for _, srv := range cluster.Servers {
			require.NotEqual(r, "consul-test-license-reset", getLicense(r, srv).LicenseID)
		}
	})

	retry.Run(t, func(r *retry.R) {
		for _, client := range cluster.Clients {
			require.NotEqual(r, "consul-test-license-reset", getLicense(r, client).LicenseID)
		}
	})
}
