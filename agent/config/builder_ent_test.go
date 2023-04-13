//go:build consulent
// +build consulent

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBuilder_validateEnterpriseConfigKeys(t *testing.T) {
	// ensure that all the enterprise configurations
	type testCase struct {
		config Config
		keys   []string
		check  func(t *testing.T, c *Config)
	}

	boolVal := true
	stringVal := "string"

	cases := map[string]testCase{
		"non_voting_server": {
			config: Config{
				ReadReplica: &boolVal,
			},
			keys: []string{"non_voting_server"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.ReadReplica)
			},
		},
		"read_replica": {
			config: Config{
				ReadReplica: &boolVal,
			},
			keys: []string{"read_replica"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.ReadReplica)
			},
		},
		"segment": {
			config: Config{
				SegmentName: &stringVal,
			},
			keys: []string{"segment"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &stringVal, c.SegmentName)
			},
		},
		"segments": {
			config: Config{
				Segments: []Segment{
					{Name: &stringVal},
				},
			},
			keys: []string{"segments"},
			check: func(t *testing.T, c *Config) {
				require.Len(t, c.Segments, 1)
				require.Equal(t, &stringVal, c.Segments[0].Name)
			},
		},
		"autopilot.redundancy_zone_tag": {
			config: Config{
				Autopilot: Autopilot{
					RedundancyZoneTag: &stringVal,
				},
			},
			keys: []string{"autopilot.redundancy_zone_tag"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &stringVal, c.Autopilot.RedundancyZoneTag)
			},
		},
		"autopilot.upgrade_version_tag": {
			config: Config{
				Autopilot: Autopilot{
					UpgradeVersionTag: &stringVal,
				},
			},
			keys: []string{"autopilot.upgrade_version_tag"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &stringVal, c.Autopilot.UpgradeVersionTag)
			},
		},
		"autopilot.disable_upgrade_migration": {
			config: Config{
				Autopilot: Autopilot{
					DisableUpgradeMigration: &boolVal,
				},
			},
			keys: []string{"autopilot.disable_upgrade_migration"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.Autopilot.DisableUpgradeMigration)
			},
		},
		"dns_config.prefer_namespace": {
			config: Config{
				DNS: DNS{
					PreferNamespace: &boolVal,
				},
			},
			keys: []string{"dns_config.prefer_namespace"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.DNS.PreferNamespace)
			},
		},
		"acl.msp_disable_bootstrap": {
			config: Config{
				ACL: ACL{
					MSPDisableBootstrap: &boolVal,
				},
			},
			keys: []string{"acl.msp_disable_bootstrap"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.ACL.MSPDisableBootstrap)
			},
		},
		"acl.tokens.managed_service_provider": {
			config: Config{
				ACL: ACL{
					Tokens: Tokens{
						ManagedServiceProvider: []ServiceProviderToken{
							{
								AccessorID: &stringVal,
								SecretID:   &stringVal,
							},
						},
					},
				},
			},
			keys: []string{"acl.tokens.managed_service_provider"},
			check: func(t *testing.T, c *Config) {
				require.Len(t, c.ACL.Tokens.ManagedServiceProvider, 1)
				require.Equal(t, &stringVal, c.ACL.Tokens.ManagedServiceProvider[0].AccessorID)
				require.Equal(t, &stringVal, c.ACL.Tokens.ManagedServiceProvider[0].SecretID)
			},
		},
		"license_path": {
			config: Config{
				LicensePath: &stringVal,
			},
			keys: []string{"license_path"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &stringVal, c.LicensePath)
			},
		},
		"reporting.license.enabled": {
			config: Config{
				Reporting: Reporting{
					License{
						Enabled: &boolVal,
					},
				},
			},
			keys: []string{"reporting.license.enabled"},
			check: func(t *testing.T, c *Config) {
				require.Equal(t, &boolVal, c.Reporting.License.Enabled)
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			errs := validateEnterpriseConfigKeys(&tcase.config)
			require.Len(t, errs, 0)
			if tcase.check != nil {
				tcase.check(t, &tcase.config)
			}
		})
	}
}
