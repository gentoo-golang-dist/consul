//go:build consulent
// +build consulent

package inspect

import (
	"testing"
	"time"

	sharedlicensing "github.com/hashicorp/go-licensing/v3"
	"github.com/mitchellh/cli"
	"github.com/sebdah/goldie/v2"
	"github.com/stretchr/testify/require"

	licensemanager "github.com/hashicorp/consul/agent/licensemanager"
)

func TestFlagOutput(t *testing.T) {
	type testCase struct {
		flags map[string]interface{}
		err   string
	}

	cases := map[string]testCase{
		"invalid-flags": {
			flags: map[string]interface{}{
				"package": "foo",
			},
			err: `invalid package: "foo"`,
		},
		"all-modules": {
			flags: map[string]interface{}{
				"modules": []string{
					"global-visibility-routing-scale",
					"governance-policy",
				},
			},
		},
		"gvrs": {
			flags: map[string]interface{}{
				"modules": []string{
					"global-visibility-routing-scale",
				},
			},
		},
		"governance": {
			flags: map[string]interface{}{
				"modules": []string{
					"governance-policy",
				},
			},
		},
		"premium": {
			flags: map[string]interface{}{
				"package": "premium",
			},
		},
		"pro": {
			flags: map[string]interface{}{
				"package": "pro",
			},
		},
		"feature-manipulation": {
			flags: map[string]interface{}{
				"modules": []string{
					"governance-policy",
				},
				"features": map[string]interface{}{
					"add": []string{
						"Network Segments",
						"Redundancy Zone",
					},
					"remove": []string{
						"SSO",
						"Admin Partitions",
					},
				},
			},
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			ui := cli.NewMockUi()

			now := time.Now()
			err := flagOutput(ui, &sharedlicensing.License{
				LicenseID:         "0a9b8746-ed34-4b5b-98f8-690acbd72bad",
				CustomerID:        "2a67dc92-8326-4079-bd29-37caf5f7a4a2",
				Product:           licensemanager.ProductName,
				InstallationID:    "*",
				IssueTime:         now.Add(-5 * time.Minute),
				StartTime:         now.Add(-2 * time.Minute),
				ExpirationTime:    now.Add(5 * time.Minute),
				TerminationTime:   now.Add(5 * time.Minute),
				IgnoreTermination: false,
				Flags:             tcase.flags,
			})

			if tcase.err != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tcase.err)
			} else {
				require.NoError(t, err)
				g := goldie.New(t, goldie.WithFixtureDir("./testdata"))
				g.Assert(t, name, ui.OutputWriter.Bytes())
			}
		})
	}
}
