package snapshot

import (
	"fmt"
	"io"
	"sort"
)

type SnapshotID int64

func (s SnapshotID) String() string {
	return fmt.Sprintf("%d", s)
}

type SnapshotIDs []SnapshotID

func (s SnapshotIDs) Len() int           { return len(s) }
func (s SnapshotIDs) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }
func (s SnapshotIDs) Less(i, j int) bool { return s[i] < s[j] }

type Librarian interface {
	Create(id SnapshotID, snap io.Reader) error
	Delete(id SnapshotID) error
	List() (SnapshotIDs, error)
}

func Rotate(l Librarian, retain int, limit int) (int, error) {
	ids, err := l.List()
	if err != nil {
		return 0, err
	}

	var deleted int
	sort.Sort(sort.Reverse(ids))
	for n, id := range ids {
		if n < retain {
			continue
		}

		if n >= retain+limit {
			break
		}

		if err := l.Delete(id); err != nil {
			return deleted, err
		}
		deleted++
	}

	return deleted, nil
}
