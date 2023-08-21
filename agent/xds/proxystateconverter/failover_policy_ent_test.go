//go:build consulent
// +build consulent

package proxystateconverter

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
)

func TestGroupTargets_OrderByLocality(t *testing.T) {
	ap1 := targetInfo{
		TargetID: "ap1",
	}
	ap2 := targetInfo{
		TargetID: "ap2",
	}
	peer1 := targetInfo{
		TargetID: "peer1",
		Region:   strPtr("us-west-2"),
	}
	peer2 := targetInfo{
		TargetID: "peer2",
		Region:   strPtr("us-west-2"),
	}
	peer3 := targetInfo{
		TargetID: "peer3",
		Region:   strPtr("us-west-1"),
	}
	peer4 := targetInfo{
		TargetID: "peer4",
		Region:   strPtr("us-west-3"),
	}
	peer5 := targetInfo{
		TargetID: "peer5",
		Region:   strPtr("us-west-4"),
	}

	type testCase struct {
		name     string
		targets  []targetInfo
		regions  []string
		expected []targetInfo
	}

	cases := []testCase{
		{
			name: "everything",
			targets: []targetInfo{
				ap2,
				peer5,
				ap1,
				peer4,
				peer1,
				peer3,
				peer2,
			},
			regions: []string{"us-west-1", "us-west-2"},
			expected: []targetInfo{
				// same dc
				ap2,
				ap1,
				// us-west-1
				peer3,
				// us-west-2
				peer1,
				peer2,
				// everything else
				peer5,
				peer4,
			},
		},
		{
			name: "without regions",
			targets: []targetInfo{
				ap2,
				peer3,
				ap1,
				peer1,
				peer2,
			},
			regions: nil,
			expected: []targetInfo{
				ap2,
				ap1,
				peer3,
				peer1,
				peer2,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dct := discoChainTargets{
				targets: tc.targets,
				failoverPolicy: structs.ServiceResolverFailoverPolicy{
					Mode:    "order-by-locality",
					Regions: tc.regions,
				},
			}

			targetGroups, err := dct.orderByLocality()
			require.NoError(t, err)

			var targets []targetInfo
			for _, group := range targetGroups {
				targets = append(targets, group.Targets...)
			}

			require.Equal(t, tc.expected, targets)
		})
	}
}

func strPtr(s string) *string {
	return &s
}
