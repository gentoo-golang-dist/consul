//go:build consulent
// +build consulent

package structs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"

	"github.com/hashicorp/consul/sdk/testutil"
)

func TestEnterprise_ServiceIntentionsConfigEntry(t *testing.T) {
	type testcase struct {
		entry        *ServiceIntentionsConfigEntry
		legacy       bool
		normalizeErr string
		validateErr  string
		// check is called between normalize and validate
		check func(t *testing.T, entry *ServiceIntentionsConfigEntry)
	}

	defaultMeta := DefaultEnterpriseMetaInDefaultPartition()

	cases := map[string]testcase{
		// ===== PEERS =====
		"cannot set source partition and peer": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						Peer: "billing",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "notallowed",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].Peer: cannot set Peer and Partition at the same time`,
		},
		"wildcard peer not allowed": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						Peer: "*",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "notallowed",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].Peer: cannot use wildcard '*' in peer`,
		},
		"peer cannot contain wildcard": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						Peer: "*abc",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "notallowed",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].Peer: cannot use wildcard '*' in peer`,
		},
		"source does not inherit the partition and namespace of the destination if peered": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
					Partition: "ap1",
				},
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: IntentionActionAllow,
						// no namespace defined
						Peer: "billing",
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, acl.EnterpriseMeta{Partition: "ap1", Namespace: "bar"}, entry.EnterpriseMeta)
				assert.Equal(t, []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default", // namespace is normalized
							Partition: "",        // partition is not normalized
						},
						Peer:       "billing",
						Action:     IntentionActionAllow,
						Precedence: 9,
						Type:       IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		// ===== PARTITIONS =====
		"empty dest or source partitions are normalized to the default": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, *defaultMeta, entry.EnterpriseMeta)
				assert.Equal(t, []*SourceIntention{
					{
						Name:           "foo",
						EnterpriseMeta: *defaultMeta,
						Action:         IntentionActionAllow,
						Precedence:     9,
						Type:           IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		"named source partitions are normalized to the config entry's partition": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, "other", entry.EnterpriseMeta.Partition)
				assert.Equal(t, []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "other",
							Namespace: acl.DefaultNamespaceName,
						},
						Action:     IntentionActionAllow,
						Precedence: 9,
						Type:       IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		"default dest partition can have sources in that partition": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
						},
						Action: IntentionActionAllow,
					},
				},
			},
		},
		"default dest partition can have sources in other partitions": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: acl.DefaultPartitionName,
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "other",
						},
						Action: IntentionActionAllow,
					},
				},
			},
		},
		"named dest partition can have sources in that partition": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "other",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "other",
						},
						Action: IntentionActionAllow,
					},
				},
			},
		},
		"named dest partition can have sources in other partitions": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "foo",
				},
				Sources: []*SourceIntention{
					{
						Name: "default",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "bar",
						},
						Action: IntentionActionAllow,
					},
				},
			},
		},
		"wildcard partitions not allowed": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "*",
				},
				Sources: []*SourceIntention{
					{
						Name: "default",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "*",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: "Partition: cannot use wildcard '*' in partition",
		},
		"cannot contain wildcard": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Partition: "*dev",
				},
				Sources: []*SourceIntention{
					{
						Name: "default",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: "*dev",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: "Partition: cannot use wildcard '*' in partition",
		},

		// ===== NAMESPACES =====
		"dest namespace has partial wildcard": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "foo*",
				},
			},
			validateErr: `Namespace: wildcard character '*' cannot be used with partial values`,
		},
		"dest namespace is wild but name is not": {
			entry: &ServiceIntentionsConfigEntry{
				Kind:           ServiceIntentions,
				Name:           "test",
				EnterpriseMeta: *WildcardEnterpriseMetaInDefaultPartition(),
			},
			validateErr: `Name: exact value cannot follow wildcard namespace`,
		},
		"source namespace has partial wildcard": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name: "foo*",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "foo*",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].Namespace: wildcard character '*' cannot be used with partial values`,
		},
		"source namespace is wild but name is not": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:           "foo",
						EnterpriseMeta: *WildcardEnterpriseMetaInDefaultPartition(),
						Action:         IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].Name: exact value cannot follow wildcard namespace`,
		},
		"empty namespaces become default": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: IntentionActionAllow,
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, *defaultMeta, entry.EnterpriseMeta)
				assert.Equal(t, []*SourceIntention{
					{
						Name:           "foo",
						EnterpriseMeta: *defaultMeta,
						Action:         IntentionActionAllow,
						Precedence:     9,
						Type:           IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		"namespaces are lowercased": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "BAR",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "BAZ",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, acl.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "bar"}, entry.EnterpriseMeta)
				assert.Equal(t, []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
							Namespace: "baz",
						},
						Action:     IntentionActionAllow,
						Precedence: 9,
						Type:       IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		"sources inherit the namespaces of the destination": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						// omitted namespace
						Action: IntentionActionAllow,
					},
					{
						Name: "gir",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "default", // explicitly default
						},
						Action: IntentionActionAllow,
					},
				},
			},
			check: func(t *testing.T, entry *ServiceIntentionsConfigEntry) {
				assert.Equal(t, acl.EnterpriseMeta{Partition: acl.DefaultPartitionName, Namespace: "bar"}, entry.EnterpriseMeta)
				assert.Equal(t, []*SourceIntention{
					{
						Name: "foo",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
							Namespace: "bar",
						},
						Action:     IntentionActionAllow,
						Precedence: 9,
						Type:       IntentionSourceConsul,
					},
					{
						Name: "gir",
						EnterpriseMeta: acl.EnterpriseMeta{
							Partition: acl.DefaultPartitionName,
							Namespace: "default",
						},
						Action:     IntentionActionAllow,
						Precedence: 9,
						Type:       IntentionSourceConsul,
					},
				}, entry.Sources)
			},
		},
		"invalid source namespace": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						// omitted namespace
						Action: IntentionActionAllow,
					},
					{
						Name: "gir",
						EnterpriseMeta: acl.EnterpriseMeta{
							Namespace: "bad.ns",
						},
						Action: IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[1].Namespace: "bad.ns" is not a valid namespace`,
		},
		"permissions not allowed on wildcarded destinations (exact ns)": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: WildcardSpecifier,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: "bar",
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						Permissions: []*IntentionPermission{
							{
								Action: IntentionActionAllow,
								HTTP: &IntentionHTTPPermission{
									PathPrefix: "/foo",
								},
							},
						},
					},
				},
			},
			validateErr: `Sources[0].Permissions cannot be specified on intentions with wildcarded destinations`,
		},
		"permissions not allowed on wildcarded destinations (wild ns)": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: WildcardSpecifier,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: WildcardSpecifier,
				},
				Sources: []*SourceIntention{
					{
						Name: "foo",
						Permissions: []*IntentionPermission{
							{
								Action: IntentionActionAllow,
								HTTP: &IntentionHTTPPermission{
									PathPrefix: "/foo",
								},
							},
						},
					},
				},
			},
			validateErr: `Sources[0].Permissions cannot be specified on intentions with wildcarded destinations`,
		},
		"local and sameness group intentions are different": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:   "foo",
						Action: IntentionActionAllow,
					},
					{
						Name:          "foo",
						SamenessGroup: "group",
						Action:        IntentionActionAllow,
					},
				},
			},
		},
		"already have a sameness group intention for source": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:          "foo",
						SamenessGroup: "group",
						Action:        IntentionActionAllow,
					},
					{
						Name:          "foo",
						SamenessGroup: "group",
						Action:        IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[1] defines sameness-group("group") "default/default/foo" more than once`,
		},
		"No * sameness groups": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:          "foo",
						SamenessGroup: "*",
						Action:        IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].SamenessGroup: cannot use wildcard '*' in sameness group`,
		},
		"sameness groups aren't allowed for legacy writes": {
			legacy: true,
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:          "foo",
						SamenessGroup: "group",
						Action:        IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].SamenessGroup cannot be set by legacy intentions`,
		},
		"sameness group and peer are mutually exclusive": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:          "foo",
						SamenessGroup: "group",
						Peer:          "cluster-01",
						Action:        IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].SamenessGroup: cannot set SamenessGroup and Peer at the same time`,
		},
		"sameness group and partition are mutually exclusive": {
			entry: &ServiceIntentionsConfigEntry{
				Kind: ServiceIntentions,
				Name: "test",
				Sources: []*SourceIntention{
					{
						Name:           "foo",
						SamenessGroup:  "group",
						EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"),
						Action:         IntentionActionAllow,
					},
				},
			},
			validateErr: `Sources[0].SamenessGroup: cannot set SamenessGroup and Partition at the same time`,
		},
	}
	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			var err error
			if tc.legacy {
				err = tc.entry.LegacyNormalize()
			} else {
				err = tc.entry.Normalize()
			}
			if tc.normalizeErr != "" {
				testutil.RequireErrorContains(t, err, tc.normalizeErr)
				return
			}
			require.NoError(t, err)

			if tc.check != nil {
				tc.check(t, tc.entry)
			}

			if tc.legacy {
				err = tc.entry.LegacyValidate()
			} else {
				err = tc.entry.Validate()
			}
			if tc.validateErr != "" {
				testutil.RequireErrorContains(t, err, tc.validateErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestEnterprise_MigrateIntentions(t *testing.T) {
	type testcase struct {
		in     Intentions
		expect []*ServiceIntentionsConfigEntry
	}

	legacyIDs := []string{
		generateUUID(),
		generateUUID(),
		generateUUID(),
	}

	// defaultMeta := DefaultEnterpriseMetaInDefaultPartition()

	anyTime := time.Now().UTC()

	cases := map[string]testcase{
		"nil": {},
		"one": {
			in: Intentions{
				{
					ID:              legacyIDs[0],
					Description:     "desc",
					SourceNS:        "gir",
					SourceName:      "foo",
					DestinationNS:   "zim",
					DestinationName: "bar",
					SourceType:      IntentionSourceConsul,
					Action:          IntentionActionAllow,
					Meta: map[string]string{
						"key1": "val1",
					},
					Precedence: 9,
					CreatedAt:  anyTime,
					UpdatedAt:  anyTime,
				},
			},
			expect: []*ServiceIntentionsConfigEntry{
				{
					Kind: ServiceIntentions,
					Name: "bar",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: acl.DefaultPartitionName,
						Namespace: "zim",
					},
					Sources: []*SourceIntention{
						{
							LegacyID:    legacyIDs[0],
							Description: "desc",
							Name:        "foo",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "gir",
							},
							Type:   IntentionSourceConsul,
							Action: IntentionActionAllow,
							LegacyMeta: map[string]string{
								"key1": "val1",
							},
							LegacyCreateTime: &anyTime,
							LegacyUpdateTime: &anyTime,
						},
					},
				},
			},
		},
		"two in same": {
			in: Intentions{
				{
					ID:              legacyIDs[0],
					Description:     "desc",
					SourceNS:        "gir",
					SourceName:      "foo",
					DestinationNS:   "zim",
					DestinationName: "bar",
					SourceType:      IntentionSourceConsul,
					Action:          IntentionActionAllow,
					Meta: map[string]string{
						"key1": "val1",
					},
					Precedence: 9,
					CreatedAt:  anyTime,
					UpdatedAt:  anyTime,
				},
				{
					ID:              legacyIDs[1],
					Description:     "desc2",
					SourceNS:        "dib",
					SourceName:      "*",
					DestinationNS:   "zim",
					DestinationName: "bar",
					SourceType:      IntentionSourceConsul,
					Action:          IntentionActionDeny,
					Meta: map[string]string{
						"key2": "val2",
					},
					Precedence: 9,
					CreatedAt:  anyTime,
					UpdatedAt:  anyTime,
				},
			},
			expect: []*ServiceIntentionsConfigEntry{
				{
					Kind: ServiceIntentions,
					Name: "bar",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: acl.DefaultPartitionName,
						Namespace: "zim",
					},
					Sources: []*SourceIntention{
						{
							LegacyID:    legacyIDs[0],
							Description: "desc",
							Name:        "foo",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "gir",
							},
							Type:   IntentionSourceConsul,
							Action: IntentionActionAllow,
							LegacyMeta: map[string]string{
								"key1": "val1",
							},
							LegacyCreateTime: &anyTime,
							LegacyUpdateTime: &anyTime,
						},
						{
							LegacyID:    legacyIDs[1],
							Description: "desc2",
							Name:        "*",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: "dib",
							},
							Type:   IntentionSourceConsul,
							Action: IntentionActionDeny,
							LegacyMeta: map[string]string{
								"key2": "val2",
							},
							LegacyCreateTime: &anyTime,
							LegacyUpdateTime: &anyTime,
						},
					},
				},
			},
		},
		"two in different": {
			in: Intentions{
				{
					ID:              legacyIDs[0],
					Description:     "desc",
					SourceName:      "foo",
					DestinationNS:   "gir",
					DestinationName: "bar",
					SourceType:      IntentionSourceConsul,
					Action:          IntentionActionAllow,
					Meta: map[string]string{
						"key1": "val1",
					},
					Precedence: 9,
					CreatedAt:  anyTime,
					UpdatedAt:  anyTime,
				},
				{
					ID:              legacyIDs[1],
					Description:     "desc2",
					SourceName:      "*",
					DestinationNS:   "zim",
					DestinationName: "bar",
					SourceType:      IntentionSourceConsul,
					Action:          IntentionActionDeny,
					Meta: map[string]string{
						"key2": "val2",
					},
					Precedence: 9,
					CreatedAt:  anyTime,
					UpdatedAt:  anyTime,
				},
			},
			expect: []*ServiceIntentionsConfigEntry{
				{
					Kind: ServiceIntentions,
					Name: "bar",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: acl.DefaultPartitionName,
						Namespace: "gir",
					},
					Sources: []*SourceIntention{
						{
							LegacyID:    legacyIDs[0],
							Description: "desc",
							Name:        "foo",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: acl.DefaultNamespaceName,
							},
							Type:   IntentionSourceConsul,
							Action: IntentionActionAllow,
							LegacyMeta: map[string]string{
								"key1": "val1",
							},
							LegacyCreateTime: &anyTime,
							LegacyUpdateTime: &anyTime,
						},
					},
				},
				{
					Kind: ServiceIntentions,
					Name: "bar",
					EnterpriseMeta: acl.EnterpriseMeta{
						Partition: acl.DefaultPartitionName,
						Namespace: "zim",
					},
					Sources: []*SourceIntention{
						{
							LegacyID:    legacyIDs[1],
							Description: "desc2",
							Name:        "*",
							EnterpriseMeta: acl.EnterpriseMeta{
								Partition: acl.DefaultPartitionName,
								Namespace: acl.DefaultNamespaceName,
							},
							Type:   IntentionSourceConsul,
							Action: IntentionActionDeny,
							LegacyMeta: map[string]string{
								"key2": "val2",
							},
							LegacyCreateTime: &anyTime,
							LegacyUpdateTime: &anyTime,
						},
					},
				},
			},
		},
	}

	for name, tc := range cases {
		tc := tc
		t.Run(name, func(t *testing.T) {
			got := MigrateIntentions(tc.in)
			require.Equal(t, tc.expect, got)
		})
	}
}
