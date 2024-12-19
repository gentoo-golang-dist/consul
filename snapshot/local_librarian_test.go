//go:build consulent

package snapshot

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/go-hclog"
)

func TestLocalLibrarian(t *testing.T) {
	dir, err := os.MkdirTemp("", "librarian")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	l, err := NewLocalLibrarian(&LocalLibrarianConfig{Path: dir}, hclog.New(nil))
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Write a random file to the snapshot path.
	safeContents := []byte("don't touch this")
	safeFilename := filepath.Join(dir, "safe.snap")
	if err := os.WriteFile(safeFilename, safeContents, os.ModePerm); err != nil {
		t.Fatalf("err: %v", err)
	}

	// Create some snapshots.
	var id SnapshotID
	var expected SnapshotIDs
	for id = 0; id < 10; id++ {
		contents := []byte(fmt.Sprintf("[ snap %d ]", id))
		if err := createWithByteSlice(l, id, dir, contents); err != nil {
			t.Fatalf("err: %v", err)
		}

		filename := filepath.Join(dir, l.makeFileName(id, ".snap"))
		written, err := os.ReadFile(filename)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if !bytes.Equal(contents, written) {
			t.Fatalf("bad: %v vs. %v", contents, written)
		}

		info, err := os.Stat(filename)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("bad: %x", perm)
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
	written, err := os.ReadFile(safeFilename)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !bytes.Equal(safeContents, written) {
		t.Fatalf("bad: %v vs. %v", safeContents, written)
	}
}

func TestLocalLibrarian_Path_Issues(t *testing.T) {
	dir, err := os.MkdirTemp("", "librarian")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	// Give a file that's not a directory.
	badPath := filepath.Join(dir, "bad")
	if err := os.WriteFile(badPath, []byte{}, os.ModePerm); err != nil {
		t.Fatalf("err: %v", err)
	}

	_, err = NewLocalLibrarian(&LocalLibrarianConfig{Path: badPath}, hclog.New(nil))
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("err: %v", err)
	}

	// Make a directory on the fly.
	newPath := filepath.Join(dir, "new", "dir", "please")
	l, err := NewLocalLibrarian(&LocalLibrarianConfig{Path: newPath}, hclog.New(nil))
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := createWithByteSlice(l, 1234, newPath, []byte("hello")); err != nil {
		t.Fatalf("err: %v", err)
	}
}

// createWithByteSlice is a testing convenience wrapper around Librarian.Create
// that will dump the provided byte slice into a temp file in the provided
// directory first.
func createWithByteSlice(l Librarian, id SnapshotID, tempDir string, data []byte) error {
	f, err := os.CreateTemp(tempDir, "scratch")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return err
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}

	return l.Create(id, f)
}
