//go:build consulent

package dns

import (
	"github.com/hashicorp/consul/acl"
)

func getTestCases() []testCaseParseLocality {
	defaultMeta := acl.EnterpriseMeta{
		Namespace: "default-ns",
		Partition: "default-ap",
	}

	testCases := []testCaseParseLocality{
		{
			name:                "test [.<namespace>.ns][.<partition>.ap][.<datacenter>.dc]",
			labels:              []string{"test-ns", "ns", "test-ap", "ap", "test-dc", "dc"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				datacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test <namespace>.<datacenter>",
			labels:              []string{"test-ns", "test-dc"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "test-ns",
				},
				peerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test [.<namespace>.ns][.<partition>.ap][.<peer>.peer]",
			labels:              []string{"test-ns", "ns", "test-ap", "ap", "test-peer", "peer"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				peer: "test-peer",
			},
			expectedOK: true,
		},
		{
			name:        "test 1 label with preferNamespace",
			labels:      []string{"test-ns"},
			defaultMeta: defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{
				preferNamespace: true,
			},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "test-ns",
				},
			},
			expectedOK: true,
		},
		{
			name:        "test 1 label without preferNamespace",
			labels:      []string{"test-dc"},
			defaultMeta: defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{
				preferNamespace: false,
			},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "default-ns",
				},
				peerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test 0 labels returns default meta",
			labels:              []string{},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult: queryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "default-ns",
					Partition: "default-ap",
				},
			},
			expectedOK: true,
		},

		{
			name:                "test 3 labels returns not found",
			labels:              []string{"test-dc", "dc", "test-blah"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: enterpriseDNSConfig{},
			expectedResult:      queryLocality{},
			expectedOK:          false,
		},
	}
	return testCases
}
