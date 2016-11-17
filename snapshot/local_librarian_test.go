package snapshot

import (
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestLocalLibrarian(t *testing.T) {
	dir, err := ioutil.TempDir("", "librarian")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	l, err := NewLocalLibrarian(dir)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Write a random file to the snapshot path.
	safeContents := []byte("don't touch this")
	safeFilename := filepath.Join(dir, "safe.snap")
	if err := ioutil.WriteFile(safeFilename, safeContents, os.ModePerm); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some snapshots.
	var id SnapshotID
	var expected SnapshotIDs
	for id = 0; id < 10; id++ {
		contents := []byte(fmt.Sprintf("[ snap %d ]", id))
		if err := l.Create(id, bytes.NewBuffer(contents)); err != nil {
			t.Fatalf("err: %v", err)
		}

		filename := filepath.Join(dir, l.makeFileName(id, ".snap"))
		written, err := ioutil.ReadFile(filename)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if !bytes.Equal(contents, written) {
			t.Fatalf("bad: %v vs. %v", contents, written)
		}

		expected = append(expected, id)
	}

	// Make sure the IDs read back correctly.
	ids, err := l.List()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	sort.Sort(ids)
	if !reflect.DeepEqual(ids, expected) {
		t.Fatalf("bad: %v vs. %v", ids, expected)
	}

	// Delete the snapshots by rotating them out.
	for id = 0; id < 10; id++ {
		n, err := Rotate(l, 0 /*retain*/, 1 /*limit*/)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if n != 1 {
			t.Fatalf("bad: %d", n)
		}
	}

	// Make sure there are no more IDs.
	ids, err = l.List()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("bad: %v", ids)
	}

	// Make sure the safe file wasn't harmed.
	written, err := ioutil.ReadFile(safeFilename)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !bytes.Equal(safeContents, written) {
		t.Fatalf("bad: %v vs. %v", safeContents, written)
	}
}
