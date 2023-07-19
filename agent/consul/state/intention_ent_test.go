//go:build consulent
// +build consulent

package state

import (
	"sort"
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
)

// TestStore_Enterprise_IntentionsListLegacy creates ConfigEntry based Intentions but with empty
// Partition or namespace fields. This is an attempt to replicate the scenario where a user has
// brought in Legacy intentions prior to Consul 1.10
func TestStore_Enterprise_IntentionsListLegacy(t *testing.T) {
	s := testConfigStateStore(t)
	lastIndex := uint64(0)
	type svc struct {
		name, ns, part string
	}
	type memorykey struct {
		src, dst svc
	}
	var (
		idMap = map[memorykey]string{}
	)
	remember := func(id string, src, dst svc) {
		idMap[memorykey{src: src, dst: dst}] = id
	}
	testIntention := func(src, dst svc) *structs.Intention {
		ret := &structs.Intention{
			ID:                   testUUID(),
			SourceNS:             src.ns,
			SourceName:           src.name,
			SourcePartition:      src.part,
			DestinationNS:        dst.ns,
			DestinationName:      dst.name,
			DestinationPartition: dst.part,
			Action:               structs.IntentionActionAllow,
			CreatedAt:            testTimeA,
			UpdatedAt:            testTimeA,
		}
		return ret
	}

	testConfigEntry := func(dst svc, srcs ...svc) *structs.ServiceIntentionsConfigEntry {
		conf := &structs.ServiceIntentionsConfigEntry{
			Kind: structs.ServiceIntentions,
			Name: dst.name,
			EnterpriseMeta: acl.EnterpriseMeta{
				Namespace: dst.ns,
				Partition: dst.part,
			},
			Meta: map[string]string{},
		}
		for _, src := range srcs {
			conf.Sources = append(conf.Sources, &structs.SourceIntention{
				LegacyID: testUUID(),
				Name:     src.name,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: src.ns,
					Partition: src.part,
				},
				Action:           structs.IntentionActionAllow,
				LegacyCreateTime: &testTimeA,
				LegacyUpdateTime: &testTimeA,
			})
		}
		return conf
	}

	clearIrrelevantFields := func(ixns ...*structs.Intention) {
		// Clear fields irrelevant for comparison.
		for _, ixn := range ixns {
			ixn.Hash = nil
			ixn.CreateIndex = 0
			ixn.ModifyIndex = 0
			ixn.CreatedAt = time.Time{}
			ixn.UpdatedAt = time.Time{}
		}
	}

	listAndCompare := func(t *testing.T, entMeta *acl.EnterpriseMeta, expected structs.Intentions) {
		t.Helper()
		idx, actual, _, err := s.Intentions(nil, entMeta)
		require.NoError(t, err)
		require.Equal(t, lastIndex, idx)

		clearIrrelevantFields(actual...)
		require.Equal(t, expected, actual)
	}

	cmpIntention := func(ixn *structs.Intention) *structs.Intention {
		ixn2 := ixn.Clone()
		ixn2.ID = idMap[memorykey{
			src: svc{
				name: ixn2.SourceName,
				ns:   ixn2.SourceNS,
				part: ixn2.SourcePartition,
			},
			dst: svc{
				name: ixn2.DestinationName,
				ns:   ixn2.DestinationNS,
				part: ixn2.DestinationPartition,
			},
		}]
		clearIrrelevantFields(ixn2)
		return ixn2
	}

	// Create a custom namespace.
	for _, ns := range []string{"default", "alpha", "beta"} {
		require.NoError(t, s.NamespaceWrite(0, &pbnamespace.Namespace{Name: ns}, false))
	}

	// Create some intentions
	confs := []*structs.ServiceIntentionsConfigEntry{
		testConfigEntry(
			svc{ns: "beta", name: "bar"},
			svc{ns: "alpha", name: "foo"},
		),
		testConfigEntry(
			svc{ns: "default", name: "bar"},
			svc{ns: "default", name: "foo"},
		),
	}

	for _, conf := range confs {
		lastIndex++
		require.NoError(t, s.EnsureConfigEntry(lastIndex, conf))
		for _, src := range conf.Sources {
			remember(src.LegacyID,
				svc{part: "", ns: src.Namespace, name: src.Name},
				svc{part: "", ns: conf.Namespace, name: conf.Name},
			)
		}
	}
	// Read it back and verify in various ways.
	t.Run("no partition, wildcard ns", func(t *testing.T) {
		expected := structs.Intentions{
			cmpIntention(testIntention(
				svc{part: "", ns: "alpha", name: "foo"}, svc{part: "", ns: "beta", name: "bar"})),
			cmpIntention(testIntention(
				svc{part: "", ns: "default", name: "foo"}, svc{part: "", ns: "default", name: "bar"})),
		}

		entMeta := &acl.EnterpriseMeta{
			Partition: "",
			Namespace: "*",
		}
		listAndCompare(t, entMeta, expected)
	})
}

func TestStore_Enterprise_IntentionsList(t *testing.T) {
	testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
		lastIndex := uint64(0)
		if legacy {
			lastIndex = 1 // minor state machine implementation difference
		}

		// Querying with no results returns nil.
		ws := memdb.NewWatchSet()
		idx, res, fromConfig, err := s.Intentions(ws, structs.WildcardEnterpriseMetaInDefaultPartition())
		require.NoError(t, err)
		require.Equal(t, !legacy, fromConfig)
		require.Nil(t, res)
		require.Equal(t, lastIndex, idx)

		type svc struct {
			name, ns, part string
		}

		testIntention := func(src, dst svc) *structs.Intention {
			ret := &structs.Intention{
				ID:                   testUUID(),
				SourceNS:             src.ns,
				SourceName:           src.name,
				SourcePartition:      src.part,
				DestinationNS:        dst.ns,
				DestinationName:      dst.name,
				DestinationPartition: dst.part,
				SourceType:           structs.IntentionSourceConsul,
				Action:               structs.IntentionActionAllow,
				Meta:                 map[string]string{},
				CreatedAt:            testTimeA,
				UpdatedAt:            testTimeA,
			}
			// clear for legacy intentions
			if legacy {
				ret.SourcePartition = ""
				ret.DestinationPartition = ""
			}
			return ret
		}

		testConfigEntry := func(dst svc, srcs ...svc) *structs.ServiceIntentionsConfigEntry {
			conf := &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: dst.name,
				EnterpriseMeta: acl.EnterpriseMeta{
					Namespace: dst.ns,
					Partition: dst.part,
				},
			}
			for _, src := range srcs {
				conf.Sources = append(conf.Sources, &structs.SourceIntention{
					LegacyID: testUUID(),
					Name:     src.name,
					EnterpriseMeta: acl.EnterpriseMeta{
						Namespace: src.ns,
						Partition: src.part,
					},
					Action:           structs.IntentionActionAllow,
					LegacyCreateTime: &testTimeA,
					LegacyUpdateTime: &testTimeA,
				})
			}
			return conf
		}

		clearIrrelevantFields := func(ixns ...*structs.Intention) {
			// Clear fields irrelevant for comparison.
			for _, ixn := range ixns {
				ixn.Hash = nil
				ixn.CreateIndex = 0
				ixn.ModifyIndex = 0
				ixn.CreatedAt = time.Time{}
				ixn.UpdatedAt = time.Time{}
			}
		}

		listAndCompare := func(t *testing.T, entMeta *acl.EnterpriseMeta, expected structs.Intentions) {
			t.Helper()
			idx, actual, fromConfig, err := s.Intentions(nil, entMeta)
			require.NoError(t, err)
			require.Equal(t, !legacy, fromConfig)
			require.Equal(t, lastIndex, idx)

			clearIrrelevantFields(actual...)
			require.Equal(t, expected, actual)
		}

		type memorykey struct {
			src, dst svc
		}

		var (
			idMap = map[memorykey]string{}
		)

		remember := func(id string, src, dst svc) {
			idMap[memorykey{src: src, dst: dst}] = id
		}

		cmpIntention := func(ixn *structs.Intention) *structs.Intention {
			ixn2 := ixn.Clone()
			ixn2.ID = idMap[memorykey{
				src: svc{
					name: ixn2.SourceName,
					ns:   ixn2.SourceNS,
					part: ixn2.SourcePartition,
				},
				dst: svc{
					name: ixn2.DestinationName,
					ns:   ixn2.DestinationNS,
					part: ixn2.DestinationPartition,
				},
			}]
			clearIrrelevantFields(ixn2)
			//nolint:staticcheck
			ixn2.UpdatePrecedence()
			return ixn2
		}

		// Create a custom namespaces.
		for _, ns := range []string{"default", "alpha", "beta"} {
			require.NoError(t, s.NamespaceWrite(0, &pbnamespace.Namespace{Name: ns}, false))
		}

		// Create some intentions
		if legacy {
			ixns := structs.Intentions{
				testIntention(svc{ns: "alpha", name: "foo"}, svc{ns: "beta", name: "bar"}),
				testIntention(svc{ns: "default", name: "foo"}, svc{ns: "default", name: "bar"}),

				testIntention(svc{ns: "alpha", name: "foo"}, svc{ns: "beta", name: "*"}),
				testIntention(svc{ns: "default", name: "foo"}, svc{ns: "default", name: "*"}),

				testIntention(svc{ns: "*", name: "*"}, svc{ns: "alpha", name: "*"}),
				testIntention(svc{ns: "*", name: "*"}, svc{ns: "beta", name: "*"}),
				testIntention(svc{ns: "*", name: "*"}, svc{ns: "default", name: "*"}),

				testIntention(svc{ns: "alpha", name: "*"}, svc{ns: "*", name: "*"}),
				testIntention(svc{ns: "beta", name: "*"}, svc{ns: "*", name: "*"}),
				testIntention(svc{ns: "default", name: "*"}, svc{ns: "*", name: "*"}),

				testIntention(svc{ns: "*", name: "*"}, svc{ns: "*", name: "*"}),
			}

			// Create
			for _, ixn := range ixns {
				lastIndex++
				require.NoError(t, s.LegacyIntentionSet(lastIndex, ixn))
				remember(ixn.ID,
					svc{
						name: ixn.SourceName,
						ns:   ixn.SourceNS,
					},
					svc{
						name: ixn.DestinationName,
						ns:   ixn.DestinationNS,
					})
			}
		} else {
			confs := []*structs.ServiceIntentionsConfigEntry{
				testConfigEntry(
					svc{ns: "beta", name: "bar"},
					svc{ns: "alpha", name: "foo"},
				),
				testConfigEntry(
					svc{ns: "default", name: "bar"},
					svc{ns: "default", name: "foo"},
				),

				testConfigEntry(
					svc{ns: "alpha", name: "*"},
					svc{ns: "*", name: "*"},
				),
				testConfigEntry(
					svc{ns: "beta", name: "*"},
					svc{ns: "alpha", name: "foo"},
					svc{ns: "*", name: "*"},
				),
				testConfigEntry(
					svc{ns: "default", name: "*"},
					svc{ns: "default", name: "foo"},
					svc{ns: "*", name: "*"},
				),

				testConfigEntry(
					svc{ns: "*", name: "*"},
					svc{ns: "alpha", name: "*"},
					svc{ns: "beta", name: "*"},
					svc{ns: "default", name: "*"},
					svc{ns: "*", name: "*"},
				),
			}

			for _, conf := range confs {
				require.NoError(t, conf.LegacyNormalize())
				require.NoError(t, conf.LegacyValidate())
				lastIndex++
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf))

				for _, src := range conf.Sources {
					remember(src.LegacyID,
						svc{part: src.Partition, ns: src.Namespace, name: src.Name},
						svc{part: conf.Partition, ns: conf.Namespace, name: conf.Name},
					)
				}
			}
		}
		require.True(t, watchFired(ws), "watch fired")

		// Read it back and verify in various ways.

		t.Run("wildcard namespace", func(t *testing.T) {
			expected := structs.Intentions{
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "bar"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "bar"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "alpha", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "beta", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
			}

			entMeta := structs.WildcardEnterpriseMetaInDefaultPartition()
			listAndCompare(t, entMeta, expected)
		})

		t.Run("default namespace via nil", func(t *testing.T) {
			expected := structs.Intentions{
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "bar"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "bar"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "alpha", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "beta", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
			}

			listAndCompare(t, nil, expected)
		})

		t.Run("default namespace explicit", func(t *testing.T) {
			expected := structs.Intentions{
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "bar"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "bar"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "alpha", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "beta", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
			}

			entMeta := &acl.EnterpriseMeta{Namespace: "default"}
			listAndCompare(t, entMeta, expected)
		})

		t.Run("alpha namespace", func(t *testing.T) {
			expected := structs.Intentions{
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "bar"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "bar"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "*"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "alpha", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "beta", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
			}

			entMeta := &acl.EnterpriseMeta{Namespace: "alpha"}
			listAndCompare(t, entMeta, expected)
		})

		t.Run("completely different namespace", func(t *testing.T) {
			expected := structs.Intentions{
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "bar"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "bar"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "alpha", name: "foo"}, svc{part: "default", ns: "beta", name: "*"})),
				//cmpIntention(testIntention(
				//	svc{part: "default", ns: "default", name: "foo"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "alpha", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "beta", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "default", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "alpha", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "beta", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "default", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
				cmpIntention(testIntention(
					svc{part: "default", ns: "*", name: "*"}, svc{part: "default", ns: "*", name: "*"})),
			}

			entMeta := &acl.EnterpriseMeta{Namespace: "wacky"}
			listAndCompare(t, entMeta, expected)
		})
	})
}

// Test the matrix of match logic.
//
// Note that this doesn't need to test the intention sort logic exhaustively
// since this is tested in their sort implementation in the structs.
// TODO(partitions): Update for partition matching
func TestStore_Enterprise_IntentionMatch_table(t *testing.T) {
	type testCase struct {
		Name     string
		Insert   [][]string   // List of intentions to insert
		Query    [][]string   // List of intentions to match
		Expected [][][]string // List of matches, where each match is a list of intentions
	}

	cases := []testCase{
		{
			"single exact namespace/name",
			[][]string{
				{"foo", "*", "default", "example"},
				{"foo", "bar", "default", "example"},
				{"foo", "baz", "default", "example"}, // shouldn't match
				{"bar", "bar", "default", "example"}, // shouldn't match
				{"bar", "*", "default", "example"},   // shouldn't match
				{"*", "*", "default", "example"},
			},
			[][]string{
				{"foo", "bar"},
			},
			[][][]string{
				{
					{"foo", "bar", "default", "example"},
					{"foo", "*", "default", "example"},
					{"*", "*", "default", "example"},
				},
			},
		},
		{
			"multiple exact namespace/name",
			[][]string{
				{"foo", "*", "default", "example"},
				{"foo", "bar", "default", "example"},
				{"foo", "baz", "default", "example"}, // shouldn't match
				{"bar", "bar", "default", "example"},
				{"bar", "*", "default", "example"},
			},
			[][]string{
				{"foo", "bar"},
				{"bar", "bar"},
			},
			[][][]string{
				{
					{"foo", "bar", "default", "example"},
					{"foo", "*", "default", "example"},
				},
				{
					{"bar", "bar", "default", "example"},
					{"bar", "*", "default", "example"},
				},
			},
		},

		{
			"single exact namespace/name with duplicate destinations",
			[][]string{
				// 4-tuple specifies src and destination to test duplicate destinations
				// with different sources. We flip them around to test in both
				// directions. The first pair are the ones searched on in both cases so
				// the duplicates need to be there.
				{"foo", "bar", "foo", "*"},
				{"foo", "bar", "bar", "*"},
				{"*", "*", "*", "*"},
			},
			[][]string{
				{"foo", "bar"},
			},
			[][][]string{
				{
					// Note the first two have the same precedence so we rely on arbitrary
					// lexicographical tie-break behavior.
					{"foo", "bar", "bar", "*"},
					{"foo", "bar", "foo", "*"},
					{"*", "*", "*", "*"},
				},
			},
		},
	}

	// testRunner implements the test for a single case, but can be
	// parameterized to run for both source and destination so we can
	// test both cases.
	testRunner := func(t *testing.T, s *Store, legacy bool, tc testCase, typ structs.IntentionMatchType) {
		// Create a custom namespaces.
		for _, ns := range []string{"default", "foo", "bar"} {
			require.NoError(t, s.NamespaceWrite(0, &pbnamespace.Namespace{Name: ns}, false))
		}

		lastIndex := uint64(0)
		if legacy {
			lastIndex = 1 // minor state machine implementation difference
		}

		// Insert the set
		var ixns []*structs.Intention
		for _, v := range tc.Insert {
			if len(v) != 4 {
				panic("invalid input")
			}
			ixn := &structs.Intention{
				ID:     testUUID(),
				Action: structs.IntentionActionAllow,
			}
			switch typ {
			case structs.IntentionMatchDestination:
				ixn.DestinationNS = v[0]
				ixn.DestinationName = v[1]
				ixn.SourceNS = v[2]
				ixn.SourceName = v[3]
			case structs.IntentionMatchSource:
				ixn.SourceNS = v[0]
				ixn.SourceName = v[1]
				ixn.DestinationNS = v[2]
				ixn.DestinationName = v[3]
			default:
				panic("unexpected")
			}
			ixns = append(ixns, ixn)
		}

		if legacy {
			for _, ixn := range ixns {
				lastIndex++
				require.NoError(t, s.LegacyIntentionSet(lastIndex, ixn))
			}
		} else {
			entries := structs.MigrateIntentions(ixns)
			for _, conf := range entries {
				require.NoError(t, conf.LegacyNormalize())
				require.NoError(t, conf.LegacyValidate())
				lastIndex++
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf))
			}
		}

		// Build the arguments
		args := &structs.IntentionQueryMatch{Type: typ}
		for _, q := range tc.Query {
			if len(q) != 2 {
				panic("invalid input")
			}
			args.Entries = append(args.Entries, structs.IntentionMatchEntry{
				Namespace: q[0],
				Name:      q[1],
			})
		}

		// Match
		_, matches, err := s.IntentionMatch(nil, args)
		require.NoError(t, err)

		// Should have equal lengths
		require.Len(t, matches, len(tc.Expected))

		// Verify matches
		for i, expected := range tc.Expected {
			for _, exp := range expected {
				if len(exp) != 4 {
					panic("invalid input")
				}
			}
			var actual [][]string
			for _, ixn := range matches[i] {
				switch typ {
				case structs.IntentionMatchDestination:
					actual = append(actual, []string{
						ixn.DestinationNS,
						ixn.DestinationName,
						ixn.SourceNS,
						ixn.SourceName,
					})
				case structs.IntentionMatchSource:
					actual = append(actual, []string{
						ixn.SourceNS,
						ixn.SourceName,
						ixn.DestinationNS,
						ixn.DestinationName,
					})
				default:
					panic("unexpected")
				}
			}

			require.Equal(t, expected, actual)
		}
	}

	for _, tc := range cases {
		t.Run(tc.Name+" (destination)", func(t *testing.T) {
			testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
				testRunner(t, s, legacy, tc, structs.IntentionMatchDestination)
			})
		})

		t.Run(tc.Name+" (source)", func(t *testing.T) {
			testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
				testRunner(t, s, legacy, tc, structs.IntentionMatchSource)
			})
		})
	}
}

func TestStore_Enterprise_IntentionMatch_SamenessGroupExpansion(t *testing.T) {
	s := NewStateStore(nil)
	idx := uint64(0)

	require.NoError(t, s.SystemMetadataSet(1, &structs.SystemMetadataEntry{
		Key:   structs.SystemMetadataIntentionFormatKey,
		Value: structs.SystemMetadataIntentionFormatConfigValue,
	}))

	require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "ap1"}))
	idx++

	require.NoError(t, s.NamespaceWrite(idx, &pbnamespace.Namespace{Name: "ns1", Partition: "ap1"}, false))
	idx++

	entMeta := acl.NewEnterpriseMetaWithPartition("ap1", "")

	require.NoError(t, s.EnsureConfigEntry(idx, &structs.SamenessGroupConfigEntry{
		Name:           "group-1",
		EnterpriseMeta: entMeta,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-01"},
			{Partition: "ap4"},
		},
	}))
	idx++

	require.NoError(t, s.EnsureConfigEntry(idx, &structs.ServiceIntentionsConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"),
		Sources: []*structs.SourceIntention{
			{Name: "something-else"},
			{
				Name:           "api",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("", "ns1"),
				SamenessGroup:  "group-1"},
		},
	}))

	args := &structs.IntentionQueryMatch{
		Type: structs.IntentionMatchDestination,
		Entries: []structs.IntentionMatchEntry{
			{
				Name:      "web",
				Partition: "ap1",
				Namespace: "ns1",
			},
		},
		WithSamenessGroups: false,
	}

	args.WithSamenessGroups = true

	t.Run("not expanded", func(t *testing.T) {
		expected := structs.Intentions{
			{
				SourceName:           "something-else",
				SourceNS:             "default",
				SourcePartition:      "",
				DestinationName:      "web",
				DestinationPartition: "ap1",
				DestinationNS:        "ns1",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
			{
				SourceName:           "api",
				SourceNS:             "ns1",
				SourcePartition:      "",
				SourceSamenessGroup:  "group-1",
				DestinationName:      "web",
				DestinationPartition: "ap1",
				DestinationNS:        "ns1",
				RaftIndex: structs.RaftIndex{
					CreateIndex: 3,
					ModifyIndex: 3,
				},
			},
		}

		finalIdx, ixnsList, err := s.IntentionMatch(nil, args)
		require.Equal(t, idx, finalIdx)
		require.NoError(t, err)
		require.Len(t, ixnsList, 1)
		require.Equal(t, expected, ixnsList[0])
	})
}

// Equivalent to TestStore_Enterprise_IntentionMatch_table but for
// IntentionMatchOne which matches a single service
// TODO(partitions): Update for partition matching
func TestStore_Enterprise_IntentionMatchOne_table(t *testing.T) {
	type testCase struct {
		Name     string
		Insert   [][]string   // List of intentions to insert
		Query    [][]string   // List of intentions to match
		Expected [][][]string // List of matches, where each match is a list of intentions
	}

	cases := []testCase{
		{
			"stress test the intention-source index on config entries",
			[][]string{
				{"default", "foo", "default", "bar"},
				{"default", "foo", "default", "baz"},
				{"default", "foo", "default", "zab"},
				{"default", "oof", "default", "bar"},
				{"default", "oof", "default", "baz"},
				{"default", "oof", "default", "zab"},
				{"other", "foo", "default", "bar"},
				{"other", "foo", "default", "baz"},
				{"other", "foo", "default", "zab"},
				{"default", "*", "default", "*"},
				{"default", "*", "other", "*"},
				{"other", "*", "default", "*"},
				{"other", "*", "other", "*"},
				{"*", "*", "*", "*"},
			},
			[][]string{
				{"default", "foo"},
				{"default", "oof"},
				{"other", "foo"},
			},
			[][][]string{
				{
					{"default", "foo", "default", "bar"},
					{"default", "foo", "default", "baz"},
					{"default", "foo", "default", "zab"},
					{"default", "*", "default", "*"},
					{"default", "*", "other", "*"},
					{"*", "*", "*", "*"},
				},
				{
					{"default", "oof", "default", "bar"},
					{"default", "oof", "default", "baz"},
					{"default", "oof", "default", "zab"},
					{"default", "*", "default", "*"},
					{"default", "*", "other", "*"},
					{"*", "*", "*", "*"},
				},
				{
					{"other", "foo", "default", "bar"},
					{"other", "foo", "default", "baz"},
					{"other", "foo", "default", "zab"},
					{"other", "*", "default", "*"},
					{"other", "*", "other", "*"},
					{"*", "*", "*", "*"},
				},
			},
		},
		{
			"single exact namespace/name",
			[][]string{
				{"foo", "*", "default", "example"},
				{"foo", "bar", "default", "example"},
				{"foo", "baz", "default", "example"}, // shouldn't match
				{"bar", "bar", "default", "example"}, // shouldn't match
				{"bar", "*", "default", "example"},   // shouldn't match
				{"*", "*", "default", "example"},
			},
			[][]string{
				{"foo", "bar"},
			},
			[][][]string{
				{
					{"foo", "bar", "default", "example"},
					{"foo", "*", "default", "example"},
					{"*", "*", "default", "example"},
				},
			},
		},
		{
			"single exact namespace/name with duplicate destinations",
			[][]string{
				// 4-tuple specifies src and destination to test duplicate destinations
				// with different sources. We flip them around to test in both
				// directions. The first pair are the ones searched on in both cases so
				// the duplicates need to be there.
				{"foo", "bar", "foo", "*"},
				{"foo", "bar", "bar", "*"},
				{"*", "*", "*", "*"},
			},
			[][]string{
				{"foo", "bar"},
			},
			[][][]string{
				{
					// Note the first two have the same precedence so we rely on arbitrary
					// lexicographical tie-break behavior.
					{"foo", "bar", "bar", "*"},
					{"foo", "bar", "foo", "*"},
					{"*", "*", "*", "*"},
				},
			},
		},
	}

	testRunner := func(t *testing.T, s *Store, legacy bool, tc testCase, typ structs.IntentionMatchType) {
		// Create a custom namespaces.
		for _, ns := range []string{"default", "foo", "bar", "other"} {
			require.NoError(t, s.NamespaceWrite(0, &pbnamespace.Namespace{Name: ns}, false))
		}

		lastIndex := uint64(0)
		if legacy {
			lastIndex = 1 // minor state machine implementation difference
		}

		// Insert the set
		var ixns []*structs.Intention
		for _, v := range tc.Insert {
			if len(v) != 4 {
				panic("invalid input")
			}
			ixn := &structs.Intention{
				ID:     testUUID(),
				Action: structs.IntentionActionAllow,
			}
			switch typ {
			case structs.IntentionMatchSource:
				ixn.SourceNS = v[0]
				ixn.SourceName = v[1]
				ixn.DestinationNS = v[2]
				ixn.DestinationName = v[3]
			case structs.IntentionMatchDestination:
				ixn.DestinationNS = v[0]
				ixn.DestinationName = v[1]
				ixn.SourceNS = v[2]
				ixn.SourceName = v[3]
			default:
				panic("unexpected")
			}
			ixns = append(ixns, ixn)
		}

		if legacy {
			for _, ixn := range ixns {
				lastIndex++
				require.NoError(t, s.LegacyIntentionSet(lastIndex, ixn))
			}
		} else {
			entries := structs.MigrateIntentions(ixns)
			for _, conf := range entries {
				require.NoError(t, conf.LegacyNormalize())
				require.NoError(t, conf.LegacyValidate())
				lastIndex++
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf))
			}
		}

		if len(tc.Expected) != len(tc.Query) {
			panic("invalid input")
		}

		for i, query := range tc.Query {
			if len(query) != 2 { // namespace+name
				panic("wrong length")
			}

			expected := tc.Expected[i]
			for _, exp := range expected {
				if len(exp) != 4 { // srcNS+srcName+dstNS+dstName
					panic("invalid input")
				}
			}

			t.Run("query: "+query[0]+"/"+query[1], func(t *testing.T) {
				// Build the arguments and match
				entry := structs.IntentionMatchEntry{
					Namespace: query[0],
					Name:      query[1],
				}
				_, matches, err := s.IntentionMatchOne(nil, entry, typ, structs.IntentionTargetService)
				require.NoError(t, err)

				// Should have equal lengths
				require.Len(t, matches, len(expected))

				// Verify matches
				var actual [][]string
				for _, ixn := range matches {
					switch typ {
					case structs.IntentionMatchDestination:
						actual = append(actual, []string{
							ixn.DestinationNS,
							ixn.DestinationName,
							ixn.SourceNS,
							ixn.SourceName,
						})
					case structs.IntentionMatchSource:
						actual = append(actual, []string{
							ixn.SourceNS,
							ixn.SourceName,
							ixn.DestinationNS,
							ixn.DestinationName,
						})
					default:
						panic("unexpected")
					}
				}
				require.Equal(t, expected, actual)
			})
		}

	}

	for _, tc := range cases {
		t.Run(tc.Name+" (destination)", func(t *testing.T) {
			testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
				testRunner(t, s, legacy, tc, structs.IntentionMatchDestination)
			})
		})

		t.Run(tc.Name+" (source)", func(t *testing.T) {
			testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
				testRunner(t, s, legacy, tc, structs.IntentionMatchSource)
			})
		})
	}
}

func TestStore_Enterprise_IntentionMatchOne_And_IntentionMatch_SamenessGroupExpansion(t *testing.T) {
	s := NewStateStore(nil)
	idx := uint64(0)

	require.NoError(t, s.SystemMetadataSet(1, &structs.SystemMetadataEntry{
		Key:   structs.SystemMetadataIntentionFormatKey,
		Value: structs.SystemMetadataIntentionFormatConfigValue,
	}))

	require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "ap1"}))
	idx++

	require.NoError(t, s.NamespaceWrite(idx, &pbnamespace.Namespace{Name: "ns1", Partition: "ap1"}, false))
	idx++

	require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "ap2"}))
	idx++

	require.NoError(t, s.NamespaceWrite(idx, &pbnamespace.Namespace{Name: "ns1", Partition: "ap2"}, false))
	idx++

	entMetaAp1 := acl.NewEnterpriseMetaWithPartition("ap1", "")
	require.NoError(t, s.EnsureConfigEntry(idx, &structs.SamenessGroupConfigEntry{
		Name:           "group-1",
		EnterpriseMeta: entMetaAp1,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-01"},
			{Partition: "ap4"},
		},
	}))
	idx++

	require.NoError(t, s.EnsureConfigEntry(idx, &structs.ServiceIntentionsConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap1", "ns1"),
		Sources: []*structs.SourceIntention{
			{
				Name:   "something-else",
				Action: structs.IntentionActionAllow,
			},
			{
				Name:           "api",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("", "ns1"),
				SamenessGroup:  "group-1",
				Action:         structs.IntentionActionDeny,
			},
		},
	}))
	idx++

	entMetaAp2 := acl.NewEnterpriseMetaWithPartition("ap2", "")
	require.NoError(t, s.EnsureConfigEntry(idx, &structs.SamenessGroupConfigEntry{
		Name:           "group-1",
		EnterpriseMeta: entMetaAp2,
		Members: []structs.SamenessGroupMember{
			{Partition: "ap4"},
			{Peer: "cluster-01"},
		},
	}))
	idx++

	require.NoError(t, s.EnsureConfigEntry(idx, &structs.ServiceConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap2", "ns1"),
		Protocol:       "http",
	}))
	idx++

	require.NoError(t, s.EnsureConfigEntry(idx, &structs.ServiceIntentionsConfigEntry{
		Name:           "web",
		EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("ap2", "ns1"),
		Sources: []*structs.SourceIntention{
			{
				Name:           "api",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("", "ns1"),
				SamenessGroup:  "group-1",
				Action:         structs.IntentionActionAllow,
			},
			{
				Name:           "*",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("", "*"),
				SamenessGroup:  "group-1",
				Action:         structs.IntentionActionDeny,
			},
			{
				Name:           "*",
				EnterpriseMeta: acl.NewEnterpriseMetaWithPartition("", "ns1"),
				SamenessGroup:  "group-1",
				Permissions: []*structs.IntentionPermission{
					{
						Action: structs.IntentionActionAllow,
						HTTP: &structs.IntentionHTTPPermission{
							PathExact: "/",
						},
					},
				},
			},
		},
	}))

	expectedDestination := structs.SimplifiedIntentions{
		{
			SourceName:           "something-else",
			SourceNS:             "default",
			SourcePartition:      "",
			DestinationName:      "web",
			DestinationPartition: "ap1",
			DestinationNS:        "ns1",
			Action:               structs.IntentionActionAllow,
			RaftIndex: structs.RaftIndex{
				CreateIndex: 5,
				ModifyIndex: 5,
			},
		},
		{
			SourceName:           "api",
			SourceNS:             "ns1",
			SourcePeer:           "cluster-01",
			SourcePartition:      "",
			DestinationName:      "web",
			DestinationPartition: "ap1",
			DestinationNS:        "ns1",
			Action:               structs.IntentionActionDeny,
			RaftIndex: structs.RaftIndex{
				CreateIndex: 5,
				ModifyIndex: 5,
			},
		},
		{
			SourceName:           "api",
			SourceNS:             "ns1",
			SourcePartition:      "ap4",
			DestinationName:      "web",
			DestinationPartition: "ap1",
			DestinationNS:        "ns1",
			Action:               structs.IntentionActionDeny,
			RaftIndex: structs.RaftIndex{
				CreateIndex: 5,
				ModifyIndex: 5,
			},
		},
	}

	t.Run("IntentionMatchOne destination matches", func(t *testing.T) {
		match := structs.IntentionMatchEntry{
			Name:      "web",
			Partition: "ap1",
			Namespace: "ns1",
		}

		finalIdx, ixns, err := s.IntentionMatchOne(nil, match, structs.IntentionMatchDestination, structs.IntentionTargetService)
		require.Equal(t, idx, finalIdx)
		require.NoError(t, err)
		require.ElementsMatch(t, expectedDestination, ixns)
	})

	t.Run("IntentionMatch destination matches", func(t *testing.T) {
		args := &structs.IntentionQueryMatch{
			Type: structs.IntentionMatchDestination,
			Entries: []structs.IntentionMatchEntry{
				{
					Name:      "web",
					Partition: "ap1",
					Namespace: "ns1",
				},
			},
			WithSamenessGroups: false,
		}

		finalIdx, ixns, err := s.IntentionMatch(nil, args)
		require.Equal(t, idx, finalIdx)
		require.NoError(t, err)
		require.Len(t, ixns, 1)
		require.ElementsMatch(t, expectedDestination, structs.SimplifiedIntentions(ixns[0]))
	})

	expectedSource := structs.SimplifiedIntentions{
		{
			SourceName:           "*",
			SourcePartition:      "ap4",
			SourceNS:             "*",
			DestinationName:      "web",
			DestinationNS:        "ns1",
			DestinationPartition: "ap2",
			Action:               structs.IntentionActionDeny,
			RaftIndex: structs.RaftIndex{
				CreateIndex: idx,
				ModifyIndex: idx,
			},
		},
		{
			SourceName:           "*",
			SourcePartition:      "ap4",
			SourceNS:             "ns1",
			DestinationName:      "web",
			DestinationNS:        "ns1",
			DestinationPartition: "ap2",
			Permissions: []*structs.IntentionPermission{
				{
					Action: structs.IntentionActionAllow,
					HTTP: &structs.IntentionHTTPPermission{
						PathExact: "/",
					},
				},
			},
			RaftIndex: structs.RaftIndex{
				CreateIndex: idx,
				ModifyIndex: idx,
			},
		},
		{
			SourceName:           "api",
			SourcePartition:      "ap4",
			SourceNS:             "ns1",
			DestinationName:      "web",
			DestinationNS:        "ns1",
			DestinationPartition: "ap2",
			Action:               structs.IntentionActionAllow,
			RaftIndex: structs.RaftIndex{
				CreateIndex: idx,
				ModifyIndex: idx,
			},
		},
		{
			SourceName:           "api",
			SourcePartition:      "ap4",
			SourceNS:             "ns1",
			DestinationName:      "web",
			DestinationNS:        "ns1",
			DestinationPartition: "ap1",
			Action:               structs.IntentionActionDeny,
			RaftIndex: structs.RaftIndex{
				CreateIndex: 5,
				ModifyIndex: 5,
			},
		},
	}

	t.Run("source matches", func(t *testing.T) {
		match := structs.IntentionMatchEntry{
			Name:      "api",
			Partition: "ap4",
			Namespace: "ns1",
		}

		finalIdx, ixns, err := s.IntentionMatchOne(nil, match, structs.IntentionMatchSource, structs.IntentionTargetService)
		require.Equal(t, idx, finalIdx)
		require.NoError(t, err)
		require.ElementsMatch(t, expectedSource, ixns)
	})

	t.Run("IntentionMatch source matches", func(t *testing.T) {
		args := &structs.IntentionQueryMatch{
			Type: structs.IntentionMatchSource,
			Entries: []structs.IntentionMatchEntry{
				{
					Name:      "api",
					Partition: "ap4",
					Namespace: "ns1",
				},
			},
			WithSamenessGroups: false,
		}
		finalIdx, ixns, err := s.IntentionMatch(nil, args)
		require.Equal(t, idx, finalIdx)
		require.NoError(t, err)
		require.Len(t, ixns, 1)
		require.ElementsMatch(t, expectedSource, structs.SimplifiedIntentions(ixns[0]))
	})
}

func TestStore_IntentionTopology_Enterprise(t *testing.T) {
	defaultNode := structs.Node{
		Node:    "foo",
		Address: "127.0.0.1",
	}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	remote := structs.Node{
		Node:      "bar",
		Address:   "127.0.0.2",
		Partition: "with-namespaces",
	}
	remoteMeta := acl.NewEnterpriseMetaWithPartition("with-namespaces", "namespace-1")

	// Setup services:
	// - consul
	// - api
	// - mysql in "with-namespaces" partition, "namespace-1" ns
	// - web
	// - terminating-gateway
	// - ingress-gateway
	// - mesh-gateway
	services := []structs.NodeService{
		{
			ID:             structs.ConsulServiceID,
			Service:        structs.ConsulServiceName,
			EnterpriseMeta: defaultMeta,
		},
		{
			ID:             "api-1",
			Service:        "api",
			EnterpriseMeta: defaultMeta,
		},
		{
			ID:             "mysql-1",
			Service:        "mysql",
			EnterpriseMeta: remoteMeta,
		},
		{
			ID:             "web-1",
			Service:        "web",
			EnterpriseMeta: defaultMeta,
		},
		{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "web-proxy-1",
			Service:        "web-proxy",
			EnterpriseMeta: defaultMeta,
		},
		{
			Kind:           structs.ServiceKindTerminatingGateway,
			ID:             "terminating-gateway-1",
			Service:        "terminating-gateway",
			EnterpriseMeta: defaultMeta,
		},
		{
			Kind:           structs.ServiceKindIngressGateway,
			ID:             "ingress-gateway-1",
			Service:        "ingress-gateway",
			EnterpriseMeta: defaultMeta,
		},
		{
			Kind:           structs.ServiceKindMeshGateway,
			ID:             "mesh-gateway-1",
			Service:        "mesh-gateway",
			EnterpriseMeta: defaultMeta,
		},
	}

	type expect struct {
		idx      uint64
		services structs.ServiceList
	}
	type testCase struct {
		name            string
		defaultDecision acl.EnforcementDecision
		intentions      []structs.ServiceIntentionsConfigEntry
		target          structs.ServiceName
		downstreams     bool
		expect          expect
	}

	run := func(t *testing.T, tc testCase, s *Store) {
		var idx uint64 = 1
		require.NoError(t, s.EnsureNode(idx, &defaultNode))
		idx++

		require.NoError(t, s.EnsureNode(idx, &remote))
		idx++

		for _, svc := range services {
			node := "foo"
			if svc.EnterpriseMeta.Partition == "with-namespaces" {
				node = "bar"
			}
			require.NoError(t, s.EnsureService(idx, node, &svc))
			idx++
		}
		for _, ixn := range tc.intentions {
			require.NoError(t, s.EnsureConfigEntry(idx, &ixn))
			idx++
		}

		idx, got, err := s.IntentionTopology(nil, tc.target, tc.downstreams, tc.defaultDecision, structs.IntentionTargetService)
		require.NoError(t, err)
		require.Equal(t, tc.expect.idx, idx)

		// ServiceList is from a map, so it is not deterministically sorted
		sort.Slice(got, func(i, j int) bool {
			return got[i].String() < got[j].String()
		})
		require.Equal(t, tc.expect.services, got)
	}

	tests := []testCase{
		{
			name:            "(upstream) cross-partition allowed by Allow defaultDecision",
			defaultDecision: acl.Allow,
			target:          structs.NewServiceName("web", &defaultMeta),
			downstreams:     false,
			expect: expect{
				idx: 6,
				services: structs.ServiceList{
					{
						Name:           "api",
						EnterpriseMeta: defaultMeta,
					},
					{
						Name:           "mysql",
						EnterpriseMeta: remoteMeta,
					},
				},
			},
		},
		{
			name:            "(upstream) cross-partition allowed by intention",
			defaultDecision: acl.Deny,
			intentions: []structs.ServiceIntentionsConfigEntry{
				{
					Kind:           structs.ServiceIntentions,
					Name:           "mysql",
					EnterpriseMeta: remoteMeta,
					Sources: []*structs.SourceIntention{
						{
							Name:           "web",
							Action:         structs.IntentionActionAllow,
							EnterpriseMeta: defaultMeta,
						},
					},
				},
			},
			target:      structs.NewServiceName("web", &defaultMeta),
			downstreams: false,
			expect: expect{
				idx: 11,
				services: structs.ServiceList{
					{
						Name:           "mysql",
						EnterpriseMeta: remoteMeta,
					},
				},
			},
		},
		{
			name:            "(downstream) cross-partition allowed by Allow defaultDecision",
			defaultDecision: acl.Allow,
			target:          structs.NewServiceName("mysql", &remoteMeta),
			downstreams:     true,
			expect: expect{
				idx: 9,
				services: structs.ServiceList{
					{
						Name:           "api",
						EnterpriseMeta: defaultMeta,
					},
					{
						Name:           "ingress-gateway",
						EnterpriseMeta: defaultMeta,
					},
					{
						Name:           "web",
						EnterpriseMeta: defaultMeta,
					},
				},
			},
		},
		{
			name:            "(downstream) cross-partition allowed by intention",
			defaultDecision: acl.Deny,
			intentions: []structs.ServiceIntentionsConfigEntry{
				{
					Kind:           structs.ServiceIntentions,
					Name:           "mysql",
					EnterpriseMeta: remoteMeta,
					Sources: []*structs.SourceIntention{
						{
							Name:           "web",
							Action:         structs.IntentionActionAllow,
							EnterpriseMeta: defaultMeta,
						},
					},
				},
			},
			target:      structs.NewServiceName("mysql", &remoteMeta),
			downstreams: true,
			expect: expect{
				idx: 11,
				services: structs.ServiceList{
					{
						Name:           "web",
						EnterpriseMeta: defaultMeta,
					},
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := testConfigStateStore(t)
			insertTestPartitions(t, s)

			run(t, tc, s)
		})
	}
}

func TestStore_IntentionTopology_Enterprise_LegacyIntentions(t *testing.T) {
	defaultNode := structs.Node{
		Node:    "foo",
		Address: "127.0.0.1",
	}
	defaultMeta := *structs.DefaultEnterpriseMetaInDefaultPartition()

	remote := structs.Node{
		Node:      "bar",
		Address:   "127.0.0.2",
		Partition: "with-namespaces",
	}
	remoteMeta := acl.NewEnterpriseMetaWithPartition("with-namespaces", "namespace-1")

	// Setup services:
	// - mysql in "with-namespaces" partition, "namespace-1" ns
	// - web in default partition and namespace
	services := []structs.NodeService{
		{
			ID:             "mysql-1",
			Service:        "mysql",
			EnterpriseMeta: remoteMeta,
		},
		{
			ID:             "web-1",
			Service:        "web",
			EnterpriseMeta: defaultMeta,
		},
		{
			Kind:           structs.ServiceKindConnectProxy,
			ID:             "web-proxy-1",
			Service:        "web-proxy",
			EnterpriseMeta: defaultMeta,
		},
	}

	type expect struct {
		idx      uint64
		services structs.ServiceList
	}
	type testCase struct {
		name            string
		defaultDecision acl.EnforcementDecision
		intentions      []structs.Intention
		target          structs.ServiceName
		downstreams     bool
		expect          expect
	}

	run := func(t *testing.T, tc testCase, s *Store) {
		var idx uint64 = 1
		require.NoError(t, s.EnsureNode(idx, &defaultNode))
		idx++

		require.NoError(t, s.EnsureNode(idx, &remote))
		idx++

		for _, svc := range services {
			node := "foo"
			if svc.EnterpriseMeta.Partition == "with-namespaces" {
				node = "bar"
			}
			require.NoError(t, s.EnsureService(idx, node, &svc))
			idx++
		}
		for _, ixn := range tc.intentions {
			require.NoError(t, s.LegacyIntentionSet(idx, &ixn))
			idx++
		}

		idx, got, err := s.IntentionTopology(nil, tc.target, tc.downstreams, tc.defaultDecision, structs.IntentionTargetService)
		require.NoError(t, err)
		require.Equal(t, tc.expect.idx, idx)

		// ServiceList is from a map, so it is not deterministically sorted
		sort.Slice(got, func(i, j int) bool {
			return got[i].String() < got[j].String()
		})
		require.Equal(t, tc.expect.services, got)
	}

	tests := []testCase{
		{
			name:            "(upstream) cross-partition allowed by intention",
			defaultDecision: acl.Deny,
			intentions: []structs.Intention{
				{
					SourceName:           "web",
					SourcePartition:      "default",
					SourceNS:             "default",
					DestinationName:      "mysql",
					DestinationNS:        "namespace-1",
					DestinationPartition: "with-namespaces",
					ID:                   testUUID(),
					Action:               structs.IntentionActionAllow,
				},
			},
			target:      structs.NewServiceName("web", &defaultMeta),
			downstreams: false,
			expect: expect{
				idx: 6,
				services: structs.ServiceList{
					{
						Name:           "mysql",
						EnterpriseMeta: remoteMeta,
					},
				},
			},
		},
		{
			name:            "(downstream) cross-partition allowed by intention",
			defaultDecision: acl.Deny,
			intentions: []structs.Intention{
				{
					SourceName:           "web",
					SourcePartition:      "default",
					SourceNS:             "default",
					DestinationName:      "mysql",
					DestinationNS:        "namespace-1",
					DestinationPartition: "with-namespaces",
					ID:                   testUUID(),
					Action:               structs.IntentionActionAllow,
				},
			},
			target:      structs.NewServiceName("mysql", &remoteMeta),
			downstreams: true,
			expect: expect{
				idx: 6,
				services: structs.ServiceList{
					{
						Name:           "web",
						EnterpriseMeta: defaultMeta,
					},
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := testPartitionStore(t)
			run(t, tc, s)
		})
	}
}

func TestStore_getSimplifiedIntentions_Enterprise(t *testing.T) {
	type testCase struct {
		name          string
		configEntries []structs.ConfigEntry
		expected      structs.SimplifiedIntentions
		expectedIdx   uint64
		intentions    structs.Intentions
	}

	testRunner := func(t *testing.T, s *Store, tc testCase) {
		idx := uint64(0)

		require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "ap1"}))
		idx++

		require.NoError(t, s.PartitionWrite(idx, &pbpartition.Partition{Name: "ap2"}))
		idx++

		for _, e := range tc.configEntries {
			require.NoError(t, s.EnsureConfigEntry(idx, e))
			idx++
		}
		tx := s.db.Txn(false)
		defer tx.Abort()

		finalIdx, ixns, err := getSimplifiedIntentions(tx, nil, tc.intentions)
		require.Equal(t, finalIdx, tc.expectedIdx)
		require.NoError(t, err)
		require.ElementsMatch(t, tc.expected, ixns)
	}

	entMeta1 := acl.NewEnterpriseMetaWithPartition("ap1", "")
	entMeta2 := acl.NewEnterpriseMetaWithPartition("ap2", "")

	webToDBAP := func(srcAP, dstAP string) *structs.Intention {
		ixn := &structs.Intention{
			SourceName:           "web",
			SourceNS:             "ns1",
			SourcePartition:      srcAP,
			DestinationName:      "db",
			DestinationNS:        "ns1",
			DestinationPartition: dstAP,
			Action:               structs.IntentionActionAllow,
		}
		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}

	webToDBPeer := func(srcPeer, dstAP string) *structs.Intention {
		ixn := &structs.Intention{
			SourceName:           "web",
			SourceNS:             "ns1",
			SourcePeer:           srcPeer,
			SourcePartition:      "",
			DestinationName:      "db",
			DestinationNS:        "ns1",
			DestinationPartition: dstAP,
			Action:               structs.IntentionActionAllow,
		}
		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}

	webToDBSamenessGroup1 := &structs.Intention{
		SourceName:           "web",
		SourceSamenessGroup:  "group-1",
		SourceNS:             "ns1",
		DestinationName:      "db",
		DestinationNS:        "ns1",
		DestinationPartition: "ap1",
		Action:               structs.IntentionActionAllow,
	}
	//nolint:staticcheck
	webToDBSamenessGroup1.UpdatePrecedence()

	webToDBSamenessGroup2 := &structs.Intention{
		SourceName:           "web",
		SourceSamenessGroup:  "group-2",
		SourceNS:             "ns1",
		DestinationName:      "db",
		DestinationNS:        "ns1",
		DestinationPartition: "ap1",
		Action:               structs.IntentionActionAllow,
	}
	//nolint:staticcheck
	webToDBSamenessGroup2.UpdatePrecedence()

	webToDBSamenessGroup2AP2 := &structs.Intention{
		SourceName:           "web",
		SourceSamenessGroup:  "group-2",
		SourceNS:             "ns1",
		DestinationName:      "db",
		DestinationNS:        "ns1",
		DestinationPartition: "ap2",
		Action:               structs.IntentionActionAllow,
	}
	//nolint:staticcheck
	webToDBSamenessGroup2AP2.UpdatePrecedence()

	otherToDBAP := func(srcAP, dstAP string) *structs.Intention {
		ixn := &structs.Intention{
			SourceName:           "other",
			SourceNS:             "ns1",
			SourcePartition:      srcAP,
			DestinationName:      "db",
			DestinationNS:        "ns1",
			DestinationPartition: dstAP,
			Action:               structs.IntentionActionAllow,
		}
		//nolint:staticcheck
		ixn.UpdatePrecedence()
		return ixn
	}

	samenessGroup1 := structs.SamenessGroupConfigEntry{
		Name:           "group-1",
		EnterpriseMeta: entMeta1,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-01"},
			{Partition: "ap4"},
		},
	}

	samenessGroup2 := structs.SamenessGroupConfigEntry{
		Name:           "group-2",
		EnterpriseMeta: entMeta1,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-02"},
			{Partition: "ap5"},
		},
	}

	samenessGroup2AP2 := structs.SamenessGroupConfigEntry{
		Name:           "group-2",
		EnterpriseMeta: entMeta2,
		Members: []structs.SamenessGroupMember{
			{Peer: "cluster-02"},
			{Partition: "ap5"},
		},
	}
	starToDBAP4 := webToDBAP("ap4", "ap1")
	starToDBAP4.SourceName = "*"
	//nolint:staticcheck
	starToDBAP4.UpdatePrecedence()

	cases := []testCase{
		{
			name:          "no sameness groups",
			configEntries: nil,
			expected: structs.SimplifiedIntentions{
				webToDBAP("ap4", "ap1"),
				webToDBAP("ap5", "ap1"),
			},
			expectedIdx: 0,
			intentions: structs.Intentions{
				webToDBAP("ap4", "ap1"),
				webToDBAP("ap5", "ap1"),
			},
		},
		{
			name:          "skipping missing sameness groups",
			configEntries: nil,
			expected: structs.SimplifiedIntentions{
				webToDBAP("ap4", "ap1"),
				webToDBAP("ap5", "ap1"),
			},
			expectedIdx: 0,
			intentions: structs.Intentions{
				webToDBAP("ap4", "ap1"),
				webToDBSamenessGroup1,
				webToDBAP("ap5", "ap1"),
			},
		},
		{
			name: "simple sameness group expansion",
			configEntries: []structs.ConfigEntry{
				&samenessGroup1,
			},
			expected: structs.SimplifiedIntentions{
				otherToDBAP("ap4", "ap1"),
				webToDBAP("ap5", "ap1"),
				webToDBPeer("cluster-01", "ap1"),
				webToDBAP("ap4", "ap1"),
			},
			expectedIdx: 2,
			intentions: structs.Intentions{
				otherToDBAP("ap4", "ap1"),
				webToDBAP("ap5", "ap1"),
				webToDBSamenessGroup1,
			},
		},
		{
			name: "overlapping intentions",
			configEntries: []structs.ConfigEntry{
				&samenessGroup1,
				&samenessGroup2,
			},
			expected: structs.SimplifiedIntentions{
				webToDBAP("ap5", "ap1"),
				starToDBAP4,
				webToDBPeer("cluster-01", "ap1"),
				webToDBAP("ap4", "ap1"),
				webToDBPeer("cluster-02", "ap1"),
			},
			expectedIdx: 3,
			intentions: structs.Intentions{
				webToDBAP("ap5", "ap1"),
				starToDBAP4,
				webToDBSamenessGroup1,
				webToDBSamenessGroup2,
			},
		},
		{
			name: "sameness groups in multiple partitions",
			configEntries: []structs.ConfigEntry{
				&samenessGroup1,
				&samenessGroup2AP2,
			},
			expected: structs.SimplifiedIntentions{
				webToDBAP("ap5", "ap1"),
				starToDBAP4,
				webToDBPeer("cluster-01", "ap1"),
				webToDBAP("ap4", "ap1"),
				webToDBPeer("cluster-02", "ap2"),
			},
			expectedIdx: 3,
			intentions: structs.Intentions{
				webToDBAP("ap5", "ap1"),
				starToDBAP4,
				webToDBSamenessGroup1,
				webToDBSamenessGroup2AP2,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := NewStateStore(nil)
			testRunner(t, s, c)
		})
	}
}
