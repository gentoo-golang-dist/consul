package snapshot

import (
	"fmt"
	"io"
	"sort"
)

type SnapshotID int64

func (s SnapshotID) String() string {
	return fmt.Sprintf("snap:%d", s)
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

func Rotate(l Librarian, retain int) error {
	ids, err := l.List()
	if err != nil {
		return err
	}

	sort.Sort(sort.Reverse(ids))
	for n, id := range ids {
		if n < retain {
			continue
		}

		if err := l.Delete(id); err != nil {
			return err
		}
	}

	return nil
}
