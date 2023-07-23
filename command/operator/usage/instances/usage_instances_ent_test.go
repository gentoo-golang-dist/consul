//go:build consulent
// +build consulent

package instances

import (
	"strings"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/stretchr/testify/require"
)

func TestUsageInstances_formatServiceCounts_Enterprise(t *testing.T) {
	usagePartitionNamespace := map[string]api.ServiceUsage{
		"dc1": {
			Services:         8,
			ServiceInstances: 8,
			ConnectServiceInstances: map[string]int{
				"connect-native":      1,
				"connect-proxy":       1,
				"ingress-gateway":     2,
				"mesh-gateway":        4,
				"terminating-gateway": 6,
			},
			BillableServiceInstances: 6,
			PartitionNamespaceServices: map[string]map[string]int{
				"a": {
					"bar":     1,
					"default": 0,
					"foo":     1,
				},
				"default": {
					"bar":     1,
					"default": 2,
					"foo":     3,
				},
			},
			PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
				"a": {
					"bar":     1,
					"default": 0,
					"foo":     3,
				},
				"default": {
					"bar":     2,
					"default": 6,
					"foo":     5,
				},
			},
			PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
				"a": {
					"bar": {
						"connect-native":      0,
						"connect-proxy":       2,
						"ingress-gateway":     0,
						"mesh-gateway":        1,
						"terminating-gateway": 0,
					},
					"default": {
						"connect-native":      4,
						"connect-proxy":       0,
						"ingress-gateway":     2,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"foo": {
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        7,
						"terminating-gateway": 5,
					},
				},
				"default": {
					"bar": {
						"connect-native":      1,
						"connect-proxy":       0,
						"ingress-gateway":     4,
						"mesh-gateway":        2,
						"terminating-gateway": 0,
					},
					"default": {
						"connect-native":      1,
						"connect-proxy":       3,
						"ingress-gateway":     3,
						"mesh-gateway":        4,
						"terminating-gateway": 9,
					},
					"foo": {
						"connect-native":      1,
						"connect-proxy":       1,
						"ingress-gateway":     1,
						"mesh-gateway":        8,
						"terminating-gateway": 4,
					},
				},
			},
		},
	}

	usagePartitionNamespaceMultiDC := map[string]api.ServiceUsage{
		"dc1": {
			Services:         8,
			ServiceInstances: 8,
			ConnectServiceInstances: map[string]int{
				"connect-native":      1,
				"connect-proxy":       1,
				"ingress-gateway":     2,
				"mesh-gateway":        4,
				"terminating-gateway": 6,
			},
			BillableServiceInstances: 6,
			PartitionNamespaceServices: map[string]map[string]int{
				"a": {
					"bar":     1,
					"default": 0,
					"foo":     1,
				},
				"default": {
					"bar":     1,
					"default": 2,
					"foo":     3,
				},
			},
			PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
				"a": {
					"bar":     1,
					"default": 0,
					"foo":     3,
				},
				"default": {
					"bar":     2,
					"default": 6,
					"foo":     5,
				},
			},
			PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
				"a": {
					"bar": {
						"connect-native":      0,
						"connect-proxy":       2,
						"ingress-gateway":     0,
						"mesh-gateway":        1,
						"terminating-gateway": 0,
					},
					"default": {
						"connect-native":      4,
						"connect-proxy":       0,
						"ingress-gateway":     2,
						"mesh-gateway":        0,
						"terminating-gateway": 0,
					},
					"foo": {
						"connect-native":      0,
						"connect-proxy":       1,
						"ingress-gateway":     0,
						"mesh-gateway":        7,
						"terminating-gateway": 5,
					},
				},
				"default": {
					"bar": {
						"connect-native":      1,
						"connect-proxy":       0,
						"ingress-gateway":     4,
						"mesh-gateway":        2,
						"terminating-gateway": 0,
					},
					"default": {
						"connect-native":      1,
						"connect-proxy":       3,
						"ingress-gateway":     3,
						"mesh-gateway":        4,
						"terminating-gateway": 9,
					},
					"foo": {
						"connect-native":      1,
						"connect-proxy":       1,
						"ingress-gateway":     1,
						"mesh-gateway":        8,
						"terminating-gateway": 4,
					},
				},
			},
		},
		"dc2": {
			Services:         25,
			ServiceInstances: 54,
			ConnectServiceInstances: map[string]int{
				"connect-native":      4,
				"connect-proxy":       5,
				"ingress-gateway":     3,
				"mesh-gateway":        8,
				"terminating-gateway": 9,
			},
			BillableServiceInstances: 22,
			PartitionNamespaceServices: map[string]map[string]int{
				"a": {
					"bar":     2,
					"default": 3,
					"foo":     3,
				},
				"default": {
					"bar":     1,
					"default": 4,
					"foo":     2,
				},
			},
			PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
				"b": {
					"bar":     2,
					"default": 7,
					"backend": 6,
				},
				"default": {
					"bar":     2,
					"default": 6,
					"backend": 5,
				},
			},
			PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
				"b": {
					"bar": {
						"connect-native":      2,
						"connect-proxy":       5,
						"ingress-gateway":     5,
						"mesh-gateway":        32,
						"terminating-gateway": 2,
					},
					"default": {
						"connect-native":      1,
						"connect-proxy":       1,
						"ingress-gateway":     2,
						"mesh-gateway":        1,
						"terminating-gateway": 8,
					},
					"backend": {
						"connect-native":      7,
						"connect-proxy":       33,
						"ingress-gateway":     31,
						"mesh-gateway":        21,
						"terminating-gateway": 11,
					},
				},
				"default": {
					"bar": {
						"connect-native":      32,
						"connect-proxy":       42,
						"ingress-gateway":     12,
						"mesh-gateway":        32,
						"terminating-gateway": 4,
					},
					"default": {
						"connect-native":      6,
						"connect-proxy":       5,
						"ingress-gateway":     8,
						"mesh-gateway":        7,
						"terminating-gateway": 6,
					},
					"backend": {
						"connect-native":      6,
						"connect-proxy":       4,
						"ingress-gateway":     2,
						"mesh-gateway":        3,
						"terminating-gateway": 8,
					},
				},
			},
		},
	}

	cases := []struct {
		name             string
		usageStats       map[string]api.ServiceUsage
		showDatacenter   bool
		expectedBillable string
		expectedConnect  string
	}{
		{
			name:       "partition and namespace in single datacenter",
			usageStats: usagePartitionNamespace,
			expectedBillable: `
Partition      Namespace      Services      Service instances
a              bar            1             1
a              default        0             0
a              foo            1             3
default        bar            1             2
default        default        2             6
default        foo            3             5
                                            
Total                         8             17`,
			expectedConnect: `
Partition      Namespace      Type                     Service instances
a              bar            connect-native           0
a              bar            connect-proxy            2
a              bar            ingress-gateway          0
a              bar            mesh-gateway             1
a              bar            terminating-gateway      0
a              default        connect-native           4
a              default        connect-proxy            0
a              default        ingress-gateway          2
a              default        mesh-gateway             0
a              default        terminating-gateway      0
a              foo            connect-native           0
a              foo            connect-proxy            1
a              foo            ingress-gateway          0
a              foo            mesh-gateway             7
a              foo            terminating-gateway      5
default        bar            connect-native           1
default        bar            connect-proxy            0
default        bar            ingress-gateway          4
default        bar            mesh-gateway             2
default        bar            terminating-gateway      0
default        default        connect-native           1
default        default        connect-proxy            3
default        default        ingress-gateway          3
default        default        mesh-gateway             4
default        default        terminating-gateway      9
default        foo            connect-native           1
default        foo            connect-proxy            1
default        foo            ingress-gateway          1
default        foo            mesh-gateway             8
default        foo            terminating-gateway      4
                                                       
Total                                                  64`,
		},
		{
			name:           "partition and namespace multi datacenter",
			usageStats:     usagePartitionNamespaceMultiDC,
			showDatacenter: true,
			expectedBillable: `
Datacenter      Partition      Namespace      Services      Service instances
dc1             a              bar            1             1
dc1             a              default        0             0
dc1             a              foo            1             3
dc1             default        bar            1             2
dc1             default        default        2             6
dc1             default        foo            3             5
dc2             b              backend        0             6
dc2             b              bar            0             2
dc2             b              default        0             7
dc2             default        backend        0             5
dc2             default        bar            1             2
dc2             default        default        4             6
                                                            
Total                                         13            45`,
			expectedConnect: `
Datacenter      Partition      Namespace      Type                     Service instances
dc1             a              bar            connect-native           0
dc1             a              bar            connect-proxy            2
dc1             a              bar            ingress-gateway          0
dc1             a              bar            mesh-gateway             1
dc1             a              bar            terminating-gateway      0
dc1             a              default        connect-native           4
dc1             a              default        connect-proxy            0
dc1             a              default        ingress-gateway          2
dc1             a              default        mesh-gateway             0
dc1             a              default        terminating-gateway      0
dc1             a              foo            connect-native           0
dc1             a              foo            connect-proxy            1
dc1             a              foo            ingress-gateway          0
dc1             a              foo            mesh-gateway             7
dc1             a              foo            terminating-gateway      5
dc1             default        bar            connect-native           1
dc1             default        bar            connect-proxy            0
dc1             default        bar            ingress-gateway          4
dc1             default        bar            mesh-gateway             2
dc1             default        bar            terminating-gateway      0
dc1             default        default        connect-native           1
dc1             default        default        connect-proxy            3
dc1             default        default        ingress-gateway          3
dc1             default        default        mesh-gateway             4
dc1             default        default        terminating-gateway      9
dc1             default        foo            connect-native           1
dc1             default        foo            connect-proxy            1
dc1             default        foo            ingress-gateway          1
dc1             default        foo            mesh-gateway             8
dc1             default        foo            terminating-gateway      4
dc2             b              backend        connect-native           7
dc2             b              backend        connect-proxy            33
dc2             b              backend        ingress-gateway          31
dc2             b              backend        mesh-gateway             21
dc2             b              backend        terminating-gateway      11
dc2             b              bar            connect-native           2
dc2             b              bar            connect-proxy            5
dc2             b              bar            ingress-gateway          5
dc2             b              bar            mesh-gateway             32
dc2             b              bar            terminating-gateway      2
dc2             b              default        connect-native           1
dc2             b              default        connect-proxy            1
dc2             b              default        ingress-gateway          2
dc2             b              default        mesh-gateway             1
dc2             b              default        terminating-gateway      8
dc2             default        backend        connect-native           6
dc2             default        backend        connect-proxy            4
dc2             default        backend        ingress-gateway          2
dc2             default        backend        mesh-gateway             3
dc2             default        backend        terminating-gateway      8
dc2             default        bar            connect-native           32
dc2             default        bar            connect-proxy            42
dc2             default        bar            ingress-gateway          12
dc2             default        bar            mesh-gateway             32
dc2             default        bar            terminating-gateway      4
dc2             default        default        connect-native           6
dc2             default        default        connect-proxy            5
dc2             default        default        ingress-gateway          8
dc2             default        default        mesh-gateway             7
dc2             default        default        terminating-gateway      6
                                                                       
Total                                                                  403`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			billableOutput, err := formatServiceCounts(tc.usageStats, true, tc.showDatacenter)
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(tc.expectedBillable), billableOutput)

			connectOutput, err := formatServiceCounts(tc.usageStats, false, tc.showDatacenter)
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(tc.expectedConnect), connectOutput)
		})
	}
}
