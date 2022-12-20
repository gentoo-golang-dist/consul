//go:build consulent
// +build consulent

package autoconf

import (
	"testing"

	"github.com/hashicorp/consul/agent/config"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/stretchr/testify/require"
)

func newEnterpriseConfig(t *testing.T) EnterpriseConfig {
	return EnterpriseConfig{
		LicenseManager:  newMockLicenseManager(t),
		LicenseUpdateCh: make(chan string, 1),
	}
}

func TestNew_Enterprise(t *testing.T) {
	type testCase struct {
		modify   func(*Config)
		err      string
		validate func(t *testing.T, ac *AutoConfig)
	}

	cases := map[string]testCase{
		"no-license-manager": {
			modify: func(c *Config) {
				c.EnterpriseConfig.LicenseManager = nil
			},
			err: "a license manager must be provided in the AutoConfig config",
		},
		"no-license-update-ch": {
			modify: func(c *Config) {
				c.EnterpriseConfig.LicenseUpdateCh = nil
			},
			// no error is needed here. If a license update chan is not provided
			// then nil will be used which will never be selectable which is fine
			// from the standpoint of this package
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := Config{
				Loader: func(source config.Source) (result config.LoadResult, err error) {
					return config.LoadResult{}, nil
				},
				DirectRPC:        newMockDirectRPC(t),
				Tokens:           newMockTokenStore(t),
				Cache:            newMockCache(t),
				TLSConfigurator:  newMockTLSConfigurator(t),
				ServerProvider:   newMockServerProvider(t),
				EnterpriseConfig: newEnterpriseConfig(t),
			}

			if tcase.modify != nil {
				tcase.modify(&cfg)
			}

			ac, err := New(cfg)
			if tcase.err != "" {
				testutil.RequireErrorContains(t, err, tcase.err)
			} else {
				require.NoError(t, err)
				require.NotNil(t, ac)
				if tcase.validate != nil {
					tcase.validate(t, ac)
				}
			}
		})
	}
}
