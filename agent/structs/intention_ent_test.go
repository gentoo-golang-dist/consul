//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
)

func TestIntention_ACLs_Enterprise(t *testing.T) {
	type testCase struct {
		intention Intention
		rules     string
		read      bool
		write     bool
	}

	cases := map[string]testCase{
		"source-sameness-group-doesnt-work-in-another-partition": {
			rules: `partition "ap2" { service "api" { policy = "deny" intentions = "read" } }`,
			intention: Intention{
				SourceNS:             "default",
				SourceName:           "api",
				SourceSamenessGroup:  "foo",
				DestinationNS:        "default",
				DestinationName:      "db",
				DestinationPartition: "ap1",
			},
			read:  false,
			write: false,
		},
		"source-sameness-group-assumes-local-partition-membership": {
			rules: `partition "ap1" { service "api" { policy = "deny" intentions = "read" } }`,
			intention: Intention{
				SourceNS:             "default",
				SourceName:           "api",
				SourceSamenessGroup:  "foo",
				DestinationNS:        "default",
				DestinationName:      "db",
				DestinationPartition: "ap1",
			},
			read:  true,
			write: false,
		},
	}

	config := acl.Config{
		WildcardName: WildcardSpecifier,
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			authz, err := acl.NewAuthorizerFromRules(tcase.rules, &config, nil)
			require.NoError(t, err)

			require.Equal(t, tcase.read, tcase.intention.CanRead(authz))
			require.Equal(t, tcase.write, tcase.intention.CanWrite(authz))
		})
	}
}
