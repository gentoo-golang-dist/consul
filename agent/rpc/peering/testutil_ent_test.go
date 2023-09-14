//go:build consulent
// +build consulent

package peering_test

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/require"
)

func newDefaultDepsEnterprise(t *testing.T, logger hclog.Logger, c *consul.Config) consul.EnterpriseDeps {
	t.Helper()

	mgr, err := licensemanager.New(logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		BuildDate:               time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC),
	})

	require.NoError(t, err)

	// with an empty string for the path this will only load the license from the env
	lic, err := licensemanager.LoadLicense("")
	require.NoError(t, err)

	_, err = mgr.Configure(lic, nil, nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go mgr.Run(ctx)

	return consul.EnterpriseDeps{
		LicenseManager: mgr,
	}
}
