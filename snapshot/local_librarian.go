package snapshot

import (
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"regexp"
)

type LocalLibrarian struct {
	path string
}

func NewLocalLibrarian(path string) (*LocalLibrarian, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat path %q: %v", path, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("path %q is not a directory")
	}

	return &LocalLibrarian{path}, nil
}

var nameRegExp = regexp.MustCompile(`^consul-(\d+).snap$`)

func (l *LocalLibrarian) makeFileName(id SnapshotID, suffix string) string {
	if suffix == "" {
		suffix = ".snap"
	}
	return fmt.Sprintf("consul-%d%s", id, suffix)
}

func (l *LocalLibrarian) Create(id SnapshotID, snap io.Reader) error {
	// Create the file with a suffix that indicates it's a temp snapshot.
	temp := filepath.Join(l.path, l.makeFileName(id, ".tmp"))
	t, err := os.Create(temp)
	if err != nil {
		return fmt.Errorf("failed to create snapshot: %v", err)
	}

	// Setting keep to true will disarm this cleanup function, otherwise we
	// will blow away the temp snapshot.
	var keep bool
	defer func() {
		if !keep {
			os.Remove(temp)
		}
	}()

	// Copy the snapshot data into the file and close it.
	if _, err := io.Copy(t, snap); err != nil {
		return fmt.Errorf("failed to copy snapshot: %v", err)
	}
	if err := t.Close(); err != nil {
		return fmt.Errorf("failed to close snapshot: %v", err)
	}

	// Move the file a name with a suffix that shows it's complete, which
	// should be atomic since it's in the same directory.
	final := filepath.Join(l.path, l.makeFileName(id, ""))
	if err := os.Rename(temp, final); err != nil {
		return fmt.Errorf("failed to finalize snapshot: %v", err)
	}

	keep = true
	return nil
}

func (l *LocalLibrarian) Delete(id SnapshotID) error {
	final := filepath.Join(l.path, l.makeFileName(id, ""))
	if err := os.Remove(final); err != nil {
		return fmt.Errorf("failed to remove snapshot %d: %v", id, err)
	}
	return nil
}

func (l *LocalLibrarian) List() (SnapshotIDs, error) {
	contents, err := ioutil.ReadDir(l.path)
	if err != nil {
		return nil, fmt.Errorf("failed to read path %q: %v", err)
	}

	var ids SnapshotIDs
	for _, info := range contents {
		m := nameRegExp.FindStringSubmatch(info.Name())
		if m == nil {
			continue
		}

		var id int64
		if _, err := fmt.Sscanf(m[1], "%d", &id); err != nil {
			return nil, fmt.Errorf("bad snapshot file name %q: %v", info.Name(), err)
		}
		ids = append(ids, SnapshotID(id))
	}

	return ids, nil
}
