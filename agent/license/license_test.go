// +build consulent

package license

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-licensing"
	"github.com/stretchr/testify/require"
)

func TestLicense_FlagsMarshal(t *testing.T) {
	licenseFlagsRaw := map[string]interface{}{
		"package": "none",
		"features": map[string]interface{}{
			"add": []string{"Automated Backups"},
		},
	}

	flagsJSON, err := json.Marshal(licenseFlagsRaw)
	require.NoError(t, err)

	raw := new(flagsRaw)
	require.NoError(t, json.Unmarshal(flagsJSON, raw))

	require.Equal(t, raw.Package, "none")
	require.Contains(t, raw.Features.Add, "Automated Backups")
	require.Empty(t, raw.Features.Remove)

	lic, err := NewLicense(&licensing.License{Flags: licenseFlagsRaw})
	require.NoError(t, err)
	require.Len(t, lic.Features.List(), 1)

	licenseFlagsRaw = map[string]interface{}{
		"package": "none",
		"features": map[string]interface{}{
			"add": []string{"not-a-feature"},
		},
	}
	_, err = NewLicense(&licensing.License{Flags: licenseFlagsRaw})
	require.Error(t, err)

	licenseFlagsRaw = map[string]interface{}{
		"package": "not-a-package",
		"features": map[string]interface{}{
			"add": []string{""},
		},
	}

	_, err = NewLicense(&licensing.License{Flags: licenseFlagsRaw})
	require.Error(t, err)
}

func TestLicense_HasFeature(t *testing.T) {
	tempLicense := &licensing.License{
		LicenseID:      "test",
		CustomerID:     "test",
		IssueTime:      time.Now(),
		StartTime:      time.Now(),
		ExpirationTime: time.Now().Add(1 * time.Hour),
		Product:        "consul",
		Flags: map[string]interface{}{
			"package": "none",
			"features": map[string]interface{}{
				"add": []string{"Automated Backups", "Automated Upgrades"},
			},
		},
	}

	l, err := NewLicense(tempLicense)
	require.NoError(t, err)

	require.False(t, l.HasFeature(FeatureReadScalability))
	require.True(t, l.HasFeature(FeatureAutoBackups))
}

func TestLicense_HasFeatureAddRemove(t *testing.T) {
	tempLicense := &licensing.License{
		LicenseID:      "test",
		CustomerID:     "test",
		IssueTime:      time.Now(),
		StartTime:      time.Now(),
		ExpirationTime: time.Now().Add(1 * time.Hour),
		Product:        "consul",
		Flags: map[string]interface{}{
			"package": "pro",
			"features": map[string]interface{}{
				"add":    []string{"Advanced Network Federation"},
				"remove": []string{"Automated Backups"},
			},
		},
	}

	l, err := NewLicense(tempLicense)
	require.NoError(t, err)

	// pro but removed
	require.False(t, l.HasFeature(FeatureAutoBackups))
	// not pro but added
	require.True(t, l.HasFeature(FeatureAdvancedFederation))
	// in Pro package
	require.True(t, l.HasFeature(FeatureNetworkSegments))
	// not pro
	require.False(t, l.HasFeature(FeatureRedundancyZone))
}

func TestLicense_json(t *testing.T) {
	cases := []struct {
		Name     string
		Input    *License
		Expected string
	}{
		{
			"Basic",
			&License{
				License: &licensing.License{
					LicenseID:       temporaryLicenseID,
					CustomerID:      temporaryLicenseID,
					IssueTime:       time.Date(2018, 8, 14, 12, 0, 0, 0, time.UTC),
					StartTime:       time.Date(2018, 8, 14, 11, 0, 0, 0, time.UTC),
					ExpirationTime:  time.Date(2019, 8, 14, 12, 0, 0, 0, time.UTC),
					TerminationTime: time.Date(2019, 8, 14, 12, 0, 0, 0, time.UTC),
					Product:         "consul-test",
					InstallationID:  "*",
					Flags: map[string]interface{}{
						"package":   "premium",
						"temporary": true,
					},
				},
				Features:  (1 << numOfFeatures) - 1,
				Temporary: true,
			},
			`
{
	"license_id": "` + temporaryLicenseID + `",
	"customer_id": "` + temporaryLicenseID + `",
	"installation_id": "*",
	"issue_time": "2018-08-14T12:00:00Z",
	"start_time": "2018-08-14T11:00:00Z",
	"expiration_time": "2019-08-14T12:00:00Z",
	"termination_time": "2019-08-14T12:00:00Z",
	"product": "consul-test",
	"flags": {
		"package": "premium",
		"temporary": true
	},
	"features": [
		"Automated Backups",
		"Automated Upgrades",
		"Enhanced Read Scalability",
		"Network Segments",
		"Redundancy Zone",
		"Advanced Network Federation",
		"Namespaces"
	],
	"temporary": true
}
				`,
		},
		{
			"Feature Remove",
			&License{
				License: &licensing.License{
					LicenseID:       temporaryLicenseID,
					CustomerID:      temporaryLicenseID,
					IssueTime:       time.Date(2018, 8, 14, 12, 0, 0, 0, time.UTC),
					StartTime:       time.Date(2018, 8, 14, 11, 0, 0, 0, time.UTC),
					ExpirationTime:  time.Date(2019, 8, 14, 12, 0, 0, 0, time.UTC),
					TerminationTime: time.Date(2019, 8, 14, 12, 0, 0, 0, time.UTC),
					Product:         "consul-test",
					InstallationID:  "*",
					Flags: map[string]interface{}{
						"package":   "premium",
						"temporary": true,
						"features": &map[string]interface{}{
							"remove": []string{
								"Enhanced Read Scalability",
								"Network Segments",
								"Redundancy Zone",
								"Advanced Network Federation",
							},
						},
					},
				},
				Features:  FeatureAutoBackups | FeatureAutoUpgrades,
				Temporary: true,
			},
			`
{
	"license_id": "` + temporaryLicenseID + `",
	"customer_id": "` + temporaryLicenseID + `",
	"installation_id": "*",
	"issue_time": "2018-08-14T12:00:00Z",
	"start_time": "2018-08-14T11:00:00Z",
	"expiration_time": "2019-08-14T12:00:00Z",
	"termination_time": "2019-08-14T12:00:00Z",
	"product": "consul-test",
	"flags": {
		"features": {
			"remove": [
				"Enhanced Read Scalability",
				"Network Segments",
				"Redundancy Zone",
				"Advanced Network Federation"
			]
		},
		"package": "premium",
		"temporary": true
	},
	"features": [
		"Automated Backups",
		"Automated Upgrades"
	],
	"temporary": true
}
				`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			require := require.New(t)
			result, err := json.MarshalIndent(tc.Input, "", "\t")
			require.NoError(err)
			require.Equal(strings.TrimSpace(tc.Expected), strings.TrimSpace(string(result)))
		})
	}
}
