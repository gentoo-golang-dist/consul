//go:build consulent

package snapshot

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"sync"
	"testing"
)

type testLibrarian struct {
	sync.RWMutex
	snaps           SnapshotIDs
	rotationEnabled bool
	listCalled      bool
}

func (l *testLibrarian) Create(id SnapshotID, snap *os.File) error {
	l.Lock()
	defer l.Unlock()

	if _, err := io.Copy(io.Discard, snap); err != nil {
		return err
	}
	l.snaps = append(l.snaps, id)
	return nil
}

func (l *testLibrarian) Delete(id SnapshotID) error {
	l.Lock()
	defer l.Unlock()

	for i := range l.snaps {
		if l.snaps[i] == id {
			l.snaps = append(l.snaps[:i], l.snaps[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("ID %d not found", id)
}

func (l *testLibrarian) List() (SnapshotIDs, error) {
	l.RLock()
	defer l.RUnlock()
	l.listCalled = true
	snaps := make(SnapshotIDs, len(l.snaps))
	copy(snaps, l.snaps)
	return snaps, nil
}

func (l *testLibrarian) RotationEnabled() bool {
	return l.rotationEnabled
}

func (l *testLibrarian) String() string {
	return "testLibrarian"
}

func TestLibrarian_Rotate(t *testing.T) {
	cases := []struct {
		input  SnapshotIDs
		retain int
		limit  int
		n      int
		output SnapshotIDs
	}{
		{ // nothing to do
			input:  SnapshotIDs{},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{},
		},
		{ // nothing to do
			input:  SnapshotIDs{1},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{1},
		},
		{ // nothing to do
			input:  SnapshotIDs{1, 2},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{1, 2},
		},
		{ // nothing to do
			input:  SnapshotIDs{1, 2, 3},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{1, 2, 3},
		},
		{ // nothing to do
			input:  SnapshotIDs{1, 2, 3, 4},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{1, 2, 3, 4},
		},
		{ // nothing to do
			input:  SnapshotIDs{1, 2, 3, 4, 5},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{1, 2, 3, 4, 5},
		},
		{ // one to delete
			input:  SnapshotIDs{1, 2, 3, 4, 5, 6},
			retain: 5,
			limit:  2,
			n:      1,
			output: SnapshotIDs{2, 3, 4, 5, 6},
		},
		{ // two to delete
			input:  SnapshotIDs{1, 2, 3, 4, 5, 6, 7},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{3, 4, 5, 6, 7},
		},
		{ // three to delete but throttled by limit
			input:  SnapshotIDs{1, 2, 3, 4, 5, 6, 7, 8},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{3, 4, 5, 6, 7, 8},
		},
		{ // many to delete but throttled by limit
			input:  SnapshotIDs{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13},
		},
		{ // making progress
			input:  SnapshotIDs{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{5, 6, 7, 8, 9, 10, 11, 12, 13},
		},
		{ // making progress
			input:  SnapshotIDs{5, 6, 7, 8, 9, 10, 11, 12, 13},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{7, 8, 9, 10, 11, 12, 13},
		},
		{ // making progress
			input:  SnapshotIDs{7, 8, 9, 10, 11, 12, 13},
			retain: 5,
			limit:  2,
			n:      2,
			output: SnapshotIDs{9, 10, 11, 12, 13},
		},
		{ // done
			input:  SnapshotIDs{9, 10, 11, 12, 13},
			retain: 5,
			limit:  2,
			n:      0,
			output: SnapshotIDs{9, 10, 11, 12, 13},
		},
	}
	for i, c := range cases {
		l := &testLibrarian{rotationEnabled: true}
		l.snaps = c.input

		n, err := Rotate(l, c.retain, c.limit)
		if err != nil {
			t.Fatalf("err (case %d): %v", i, err)
		}
		if n != c.n {
			t.Fatalf("bad (case %d): %d vs. %d", i, n, c.n)
		}
		output, err := l.List()
		if err != nil {
			t.Fatalf("err (case %d): %v", i, err)
		}
		sort.Sort(output)
		if !reflect.DeepEqual(output, c.output) {
			t.Fatalf("bad (case %d): %v vs. %v", i, output, c.output)
		}
	}
}
