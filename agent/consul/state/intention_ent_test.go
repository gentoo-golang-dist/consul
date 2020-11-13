// +build consulent

package state

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
)

func TestStore_Enterprise_IntentionsList(t *testing.T) {
	testBothIntentionFormats(t, func(t *testing.T, s *Store, legacy bool) {
		lastIndex := uint64(0)
		if legacy {
			lastIndex = 1 // minor state machine implementation difference
		}

		// Querying with no results returns nil.
		ws := memdb.NewWatchSet()
		idx, res, fromConfig, err := s.Intentions(ws, structs.WildcardEnterpriseMeta())
		require.NoError(t, err)
		require.Equal(t, !legacy, fromConfig)
		require.Nil(t, res)
		require.Equal(t, lastIndex, idx)

		testIntention := func(srcNS, src, dstNS, dst string) *structs.Intention {
			return &structs.Intention{
				ID:              testUUID(),
				SourceNS:        srcNS,
				SourceName:      src,
				DestinationNS:   dstNS,
				DestinationName: dst,
				SourceType:      structs.IntentionSourceConsul,
				Action:          structs.IntentionActionAllow,
				Meta:            map[string]string{},
				CreatedAt:       testTimeA,
				UpdatedAt:       testTimeA,
			}
		}

		testConfigEntry := func(dstNS, dst string, srcTuples ...string) *structs.ServiceIntentionsConfigEntry {
			if len(srcTuples)%2 != 0 {
				panic("incorrect usage; need pairs of source stuff")
			}
			conf := &structs.ServiceIntentionsConfigEntry{
				Kind: structs.ServiceIntentions,
				Name: dst,
				EnterpriseMeta: structs.EnterpriseMeta{
					Namespace: dstNS,
				},
			}
			for i := 0; i < len(srcTuples); i += 2 {
				srcNS, src := srcTuples[i], srcTuples[i+1]
				conf.Sources = append(conf.Sources, &structs.SourceIntention{
					LegacyID: testUUID(),
					Name:     src,
					EnterpriseMeta: structs.EnterpriseMeta{
						Namespace: srcNS,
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

		listAndCompare := func(t *testing.T, entMeta *structs.EnterpriseMeta, expected structs.Intentions) {
			t.Helper()
			idx, actual, fromConfig, err := s.Intentions(nil, entMeta)
			require.NoError(t, err)
			require.Equal(t, !legacy, fromConfig)
			require.Equal(t, lastIndex, idx)

			clearIrrelevantFields(actual...)
			require.Equal(t, expected, actual)
		}

		type memorykey struct {
			srcNS, src, dstNS, dst string
		}

		var (
			idMap = map[memorykey]string{}
		)

		remember := func(id, srcNS, src, dstNS, dst string) {
			idMap[memorykey{srcNS, src, dstNS, dst}] = id
		}

		cmpIntention := func(ixn *structs.Intention) *structs.Intention {
			ixn2 := ixn.Clone()
			ixn2.ID = idMap[memorykey{
				ixn2.SourceNS, ixn2.SourceName, ixn2.DestinationNS, ixn2.DestinationName,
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
				testIntention("alpha", "foo", "beta", "bar"),
				testIntention("default", "foo", "default", "bar"),

				testIntention("alpha", "foo", "beta", "*"),
				testIntention("default", "foo", "default", "*"),

				testIntention("*", "*", "alpha", "*"),
				testIntention("*", "*", "beta", "*"),
				testIntention("*", "*", "default", "*"),

				testIntention("alpha", "*", "*", "*"),
				testIntention("beta", "*", "*", "*"),
				testIntention("default", "*", "*", "*"),

				testIntention("*", "*", "*", "*"),
			}

			// Create
			for _, ixn := range ixns {
				lastIndex++
				require.NoError(t, s.LegacyIntentionSet(lastIndex, ixn))
				remember(ixn.ID,
					ixn.SourceNS, ixn.SourceName,
					ixn.DestinationNS, ixn.DestinationName)
			}
		} else {
			confs := []*structs.ServiceIntentionsConfigEntry{
				testConfigEntry("beta", "bar", "alpha", "foo"),
				testConfigEntry("default", "bar", "default", "foo"),

				testConfigEntry("alpha", "*", "*", "*"),
				testConfigEntry("beta", "*",
					"alpha", "foo",
					"*", "*",
				),
				testConfigEntry("default", "*",
					"default", "foo",
					"*", "*",
				),

				testConfigEntry("*", "*",
					"alpha", "*",
					"beta", "*",
					"default", "*",
					"*", "*",
				),
			}

			for _, conf := range confs {
				require.NoError(t, conf.LegacyNormalize())
				require.NoError(t, conf.LegacyValidate())
				lastIndex++
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf, &conf.EnterpriseMeta))

				for _, src := range conf.Sources {
					remember(src.LegacyID,
						src.Namespace, src.Name,
						conf.Namespace, conf.Name)
				}
			}
		}
		require.True(t, watchFired(ws), "watch fired")

		// Read it back and verify in various ways.

		t.Run("wildcard namespace", func(t *testing.T) {
			expected := structs.Intentions{
				cmpIntention(testIntention("alpha", "foo", "beta", "bar")),
				cmpIntention(testIntention("default", "foo", "default", "bar")),
				cmpIntention(testIntention("alpha", "foo", "beta", "*")),
				cmpIntention(testIntention("default", "foo", "default", "*")),
				cmpIntention(testIntention("*", "*", "alpha", "*")),
				cmpIntention(testIntention("*", "*", "beta", "*")),
				cmpIntention(testIntention("*", "*", "default", "*")),
				cmpIntention(testIntention("alpha", "*", "*", "*")),
				cmpIntention(testIntention("beta", "*", "*", "*")),
				cmpIntention(testIntention("default", "*", "*", "*")),
				cmpIntention(testIntention("*", "*", "*", "*")),
			}

			entMeta := structs.WildcardEnterpriseMeta()
			listAndCompare(t, entMeta, expected)
		})

		t.Run("default namespace via nil", func(t *testing.T) {
			expected := structs.Intentions{
				// cmpIntention(testIntention("alpha", "foo", "beta", "bar")),
				cmpIntention(testIntention("default", "foo", "default", "bar")),
				// cmpIntention(testIntention("alpha", "foo", "beta", "*")),
				cmpIntention(testIntention("default", "foo", "default", "*")),
				cmpIntention(testIntention("*", "*", "alpha", "*")),
				cmpIntention(testIntention("*", "*", "beta", "*")),
				cmpIntention(testIntention("*", "*", "default", "*")),
				cmpIntention(testIntention("alpha", "*", "*", "*")),
				cmpIntention(testIntention("beta", "*", "*", "*")),
				cmpIntention(testIntention("default", "*", "*", "*")),
				cmpIntention(testIntention("*", "*", "*", "*")),
			}

			listAndCompare(t, nil, expected)
		})

		t.Run("default namespace explicit", func(t *testing.T) {
			expected := structs.Intentions{
				// cmpIntention(testIntention("alpha", "foo", "beta", "bar")),
				cmpIntention(testIntention("default", "foo", "default", "bar")),
				// cmpIntention(testIntention("alpha", "foo", "beta", "*")),
				cmpIntention(testIntention("default", "foo", "default", "*")),
				cmpIntention(testIntention("*", "*", "alpha", "*")),
				cmpIntention(testIntention("*", "*", "beta", "*")),
				cmpIntention(testIntention("*", "*", "default", "*")),
				cmpIntention(testIntention("alpha", "*", "*", "*")),
				cmpIntention(testIntention("beta", "*", "*", "*")),
				cmpIntention(testIntention("default", "*", "*", "*")),
				cmpIntention(testIntention("*", "*", "*", "*")),
			}

			entMeta := &structs.EnterpriseMeta{Namespace: "default"}
			listAndCompare(t, entMeta, expected)
		})

		t.Run("alpha namespace", func(t *testing.T) {
			expected := structs.Intentions{
				cmpIntention(testIntention("alpha", "foo", "beta", "bar")),
				// cmpIntention(testIntention("default", "foo", "default", "bar")),
				cmpIntention(testIntention("alpha", "foo", "beta", "*")),
				// cmpIntention(testIntention("default", "foo", "default", "*")),
				cmpIntention(testIntention("*", "*", "alpha", "*")),
				cmpIntention(testIntention("*", "*", "beta", "*")),
				cmpIntention(testIntention("*", "*", "default", "*")),
				cmpIntention(testIntention("alpha", "*", "*", "*")),
				cmpIntention(testIntention("beta", "*", "*", "*")),
				cmpIntention(testIntention("default", "*", "*", "*")),
				cmpIntention(testIntention("*", "*", "*", "*")),
			}

			entMeta := &structs.EnterpriseMeta{Namespace: "alpha"}
			listAndCompare(t, entMeta, expected)
		})

		t.Run("completely different namespace", func(t *testing.T) {
			expected := structs.Intentions{
				// cmpIntention(testIntention("alpha", "foo", "beta", "bar")),
				// cmpIntention(testIntention("default", "foo", "default", "bar")),
				// cmpIntention(testIntention("alpha", "foo", "beta", "*")),
				// cmpIntention(testIntention("default", "foo", "default", "*")),
				cmpIntention(testIntention("*", "*", "alpha", "*")),
				cmpIntention(testIntention("*", "*", "beta", "*")),
				cmpIntention(testIntention("*", "*", "default", "*")),
				cmpIntention(testIntention("alpha", "*", "*", "*")),
				cmpIntention(testIntention("beta", "*", "*", "*")),
				cmpIntention(testIntention("default", "*", "*", "*")),
				cmpIntention(testIntention("*", "*", "*", "*")),
			}

			entMeta := &structs.EnterpriseMeta{Namespace: "wacky"}
			listAndCompare(t, entMeta, expected)
		})
	})
}

// Test the matrix of match logic.
//
// Note that this doesn't need to test the intention sort logic exhaustively
// since this is tested in their sort implementation in the structs.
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
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf, &conf.EnterpriseMeta))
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

// Equivalent to TestStore_Enterprise_IntentionMatch_table but for
// IntentionMatchOne which matches a single service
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
				require.NoError(t, s.EnsureConfigEntry(lastIndex, conf, &conf.EnterpriseMeta))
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
				_, matches, err := s.IntentionMatchOne(nil, entry, typ)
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
