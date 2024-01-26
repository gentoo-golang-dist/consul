//go:build consulent

package discovery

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
			enterpriseDNSConfig: EnterpriseDNSConfig{},
			expectedResult: QueryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				Datacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test <namespace>.<datacenter>",
			labels:              []string{"test-ns", "test-dc"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: EnterpriseDNSConfig{},
			expectedResult: QueryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "test-ns",
				},
				PeerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test [.<namespace>.ns][.<partition>.ap][.<peer>.peer]",
			labels:              []string{"test-ns", "ns", "test-ap", "ap", "test-peer", "peer"},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: EnterpriseDNSConfig{},
			expectedResult: QueryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "test-ns",
					Partition: "test-ap",
				},
				Peer: "test-peer",
			},
			expectedOK: true,
		},
		{
			name:        "test 1 label with preferNamespace",
			labels:      []string{"test-ns"},
			defaultMeta: defaultMeta,
			enterpriseDNSConfig: EnterpriseDNSConfig{
				PreferNamespace: true,
			},
			expectedResult: QueryLocality{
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
			enterpriseDNSConfig: EnterpriseDNSConfig{
				PreferNamespace: false,
			},
			expectedResult: QueryLocality{
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "default-ap",
					Namespace: "default-ns",
				},
				PeerOrDatacenter: "test-dc",
			},
			expectedOK: true,
		},
		{
			name:                "test 0 labels returns default meta",
			labels:              []string{},
			defaultMeta:         defaultMeta,
			enterpriseDNSConfig: EnterpriseDNSConfig{},
			expectedResult: QueryLocality{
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
			enterpriseDNSConfig: EnterpriseDNSConfig{},
			expectedResult:      QueryLocality{},
			expectedOK:          false,
		},
	}
	return testCases
}
