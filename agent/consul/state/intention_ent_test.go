// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	memdb "github.com/hashicorp/go-memdb"
	"github.com/stretchr/testify/require"
)

func TestStore_Enterprise_IntentionsList(t *testing.T) {
	s := testStateStore(t)

	// Querying with no results returns nil.
	ws := memdb.NewWatchSet()
	idx, res, err := s.Intentions(ws, structs.WildcardEnterpriseMeta())
	require.NoError(t, err)
	require.Nil(t, res)
	require.Equal(t, uint64(1), idx)

	testIntention := func(srcNS, src, dstNS, dst string) *structs.Intention {
		return &structs.Intention{
			ID:              testUUID(),
			SourceNS:        srcNS,
			SourceName:      src,
			DestinationNS:   dstNS,
			DestinationName: dst,
			Meta:            map[string]string{},
		}
	}

	cmpIntention := func(ixn *structs.Intention, id string, index uint64) *structs.Intention {
		ixn.ID = id
		ixn.CreateIndex = index
		ixn.ModifyIndex = index
		ixn.UpdatePrecedence() // to match what is returned...
		return ixn
	}

	// Create some intentions
	ixns := structs.Intentions{
		testIntention("*", "*", "beta", "*"),
		testIntention("beta", "*", "*", "*"),
		testIntention("*", "*", "alpha", "*"),
		testIntention("alpha", "*", "*", "*"),
		testIntention("alpha", "foo", "beta", "*"),
		testIntention("alpha", "foo", "beta", "bar"),
		testIntention("default", "foo", "default", "bar"),
		testIntention("default", "foo", "default", "*"),
		testIntention("*", "*", "default", "*"),
		testIntention("default", "*", "*", "*"),
		testIntention("*", "*", "*", "*"),
	}

	// Create
	for i, ixn := range ixns {
		require.NoError(t, s.IntentionSet(uint64(1+i), ixn))
	}
	require.True(t, watchFired(ws), "watch fired")

	t.Run("wildcard namespace", func(t *testing.T) {
		// Read it back and verify.
		expected := structs.Intentions{
			cmpIntention(testIntention("*", "*", "beta", "*"), ixns[0].ID, 1),
			cmpIntention(testIntention("beta", "*", "*", "*"), ixns[1].ID, 2),
			cmpIntention(testIntention("*", "*", "alpha", "*"), ixns[2].ID, 3),
			cmpIntention(testIntention("alpha", "*", "*", "*"), ixns[3].ID, 4),
			cmpIntention(testIntention("alpha", "foo", "beta", "*"), ixns[4].ID, 5),
			cmpIntention(testIntention("alpha", "foo", "beta", "bar"), ixns[5].ID, 6),
			cmpIntention(testIntention("default", "foo", "default", "bar"), ixns[6].ID, 7),
			cmpIntention(testIntention("default", "foo", "default", "*"), ixns[7].ID, 8),
			cmpIntention(testIntention("*", "*", "default", "*"), ixns[8].ID, 9),
			cmpIntention(testIntention("default", "*", "*", "*"), ixns[9].ID, 10),
			cmpIntention(testIntention("*", "*", "*", "*"), ixns[10].ID, 11),
		}

		entMeta := structs.WildcardEnterpriseMeta()
		idx, actual, err := s.Intentions(nil, entMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(11))
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("default namespace via nil", func(t *testing.T) {
		// Read it back and verify.
		expected := structs.Intentions{
			cmpIntention(testIntention("*", "*", "beta", "*"), ixns[0].ID, 1),
			cmpIntention(testIntention("beta", "*", "*", "*"), ixns[1].ID, 2),
			cmpIntention(testIntention("*", "*", "alpha", "*"), ixns[2].ID, 3),
			cmpIntention(testIntention("alpha", "*", "*", "*"), ixns[3].ID, 4),
			// cmpIntention(testIntention("alpha", "foo", "beta", "*"), ixns[4].ID, 5),
			// cmpIntention(testIntention("alpha", "foo", "beta", "bar"), ixns[5].ID, 6),
			cmpIntention(testIntention("default", "foo", "default", "bar"), ixns[6].ID, 7),
			cmpIntention(testIntention("default", "foo", "default", "*"), ixns[7].ID, 8),
			cmpIntention(testIntention("*", "*", "default", "*"), ixns[8].ID, 9),
			cmpIntention(testIntention("default", "*", "*", "*"), ixns[9].ID, 10),
			cmpIntention(testIntention("*", "*", "*", "*"), ixns[10].ID, 11),
		}

		idx, actual, err := s.Intentions(nil, nil)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(11))
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("default namespace explicit", func(t *testing.T) {
		// Read it back and verify.
		expected := structs.Intentions{
			cmpIntention(testIntention("*", "*", "beta", "*"), ixns[0].ID, 1),
			cmpIntention(testIntention("beta", "*", "*", "*"), ixns[1].ID, 2),
			cmpIntention(testIntention("*", "*", "alpha", "*"), ixns[2].ID, 3),
			cmpIntention(testIntention("alpha", "*", "*", "*"), ixns[3].ID, 4),
			// cmpIntention(testIntention("alpha", "foo", "beta", "*"), ixns[4].ID, 5),
			// cmpIntention(testIntention("alpha", "foo", "beta", "bar"), ixns[5].ID, 6),
			cmpIntention(testIntention("default", "foo", "default", "bar"), ixns[6].ID, 7),
			cmpIntention(testIntention("default", "foo", "default", "*"), ixns[7].ID, 8),
			cmpIntention(testIntention("*", "*", "default", "*"), ixns[8].ID, 9),
			cmpIntention(testIntention("default", "*", "*", "*"), ixns[9].ID, 10),
			cmpIntention(testIntention("*", "*", "*", "*"), ixns[10].ID, 11),
		}

		entMeta := &structs.EnterpriseMeta{Namespace: "default"}
		idx, actual, err := s.Intentions(nil, entMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(11))
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("alpha namespace", func(t *testing.T) {
		// Read it back and verify.
		expected := structs.Intentions{
			cmpIntention(testIntention("*", "*", "beta", "*"), ixns[0].ID, 1),
			cmpIntention(testIntention("beta", "*", "*", "*"), ixns[1].ID, 2),
			cmpIntention(testIntention("*", "*", "alpha", "*"), ixns[2].ID, 3),
			cmpIntention(testIntention("alpha", "*", "*", "*"), ixns[3].ID, 4),
			cmpIntention(testIntention("alpha", "foo", "beta", "*"), ixns[4].ID, 5),
			cmpIntention(testIntention("alpha", "foo", "beta", "bar"), ixns[5].ID, 6),
			// cmpIntention(testIntention("default", "foo", "default", "bar"), ixns[6].ID, 7),
			// cmpIntention(testIntention("default", "foo", "default", "*"), ixns[7].ID, 8),
			cmpIntention(testIntention("*", "*", "default", "*"), ixns[8].ID, 9),
			cmpIntention(testIntention("default", "*", "*", "*"), ixns[9].ID, 10),
			cmpIntention(testIntention("*", "*", "*", "*"), ixns[10].ID, 11),
		}

		entMeta := &structs.EnterpriseMeta{Namespace: "alpha"}
		idx, actual, err := s.Intentions(nil, entMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(11))
		require.ElementsMatch(t, expected, actual)
	})

	t.Run("completely different namespace", func(t *testing.T) {
		// Read it back and verify.
		expected := structs.Intentions{
			cmpIntention(testIntention("*", "*", "beta", "*"), ixns[0].ID, 1),
			cmpIntention(testIntention("beta", "*", "*", "*"), ixns[1].ID, 2),
			cmpIntention(testIntention("*", "*", "alpha", "*"), ixns[2].ID, 3),
			cmpIntention(testIntention("alpha", "*", "*", "*"), ixns[3].ID, 4),
			// cmpIntention(testIntention("alpha", "foo", "beta", "*"), ixns[4].ID, 5),
			// cmpIntention(testIntention("alpha", "foo", "beta", "bar"), ixns[5].ID, 6),
			// cmpIntention(testIntention("default", "foo", "default", "bar"), ixns[6].ID, 7),
			// cmpIntention(testIntention("default", "foo", "default", "*"), ixns[7].ID, 8),
			cmpIntention(testIntention("*", "*", "default", "*"), ixns[8].ID, 9),
			cmpIntention(testIntention("default", "*", "*", "*"), ixns[9].ID, 10),
			cmpIntention(testIntention("*", "*", "*", "*"), ixns[10].ID, 11),
		}

		entMeta := &structs.EnterpriseMeta{Namespace: "wacky"}
		idx, actual, err := s.Intentions(nil, entMeta)
		require.NoError(t, err)
		require.Equal(t, idx, uint64(11))
		require.ElementsMatch(t, expected, actual)
	})
}
