// +build consulent

package snapshot

import (
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"regexp"
)

// LocalLibrarianConfig configures a local librarian.
type LocalLibrarianConfig struct {
	// Path is the local directory to use for snapshots.
	Path string
}

// LocalLibrarian stores snapshots in a local directory.
type LocalLibrarian struct {
	// config is the configuration of the librarian as given at create time.
	config *LocalLibrarianConfig
}

// NewLocalLibrarian returns a new local librarian for the given path.
func NewLocalLibrarian(config *LocalLibrarianConfig) (*LocalLibrarian, error) {
	path := config.Path
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, fmt.Errorf("failed to create %q: %v", path, err)
		}
	} else {
		if err != nil {
			return nil, fmt.Errorf("failed to stat path %q: %v", path, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("path %q is not a directory", path)
		}
	}

	return &LocalLibrarian{config}, nil
}

// nameRegExp lets us filter the path's contents for snapshots.
var nameRegExp = regexp.MustCompile(`^consul-(\d+).snap$`)

// makeFileName returns a file name for the given snapshot ID and suffix.
func (l *LocalLibrarian) makeFileName(id SnapshotID, suffix string) string {
	if suffix == "" {
		suffix = ".snap"
	}
	return fmt.Sprintf("consul-%d%s", id, suffix)
}

// See Librarian.
func (l *LocalLibrarian) Create(id SnapshotID, snap io.Reader) error {
	// Create the file with a suffix that indicates it's a temp snapshot.
	temp := filepath.Join(l.config.Path, l.makeFileName(id, ".tmp"))
	t, err := os.OpenFile(temp, os.O_CREATE|os.O_RDWR, 0600)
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
	final := filepath.Join(l.config.Path, l.makeFileName(id, ""))
	if err := os.Rename(temp, final); err != nil {
		return fmt.Errorf("failed to finalize snapshot: %v", err)
	}

	keep = true
	return nil
}

// See Librarian.
func (l *LocalLibrarian) Delete(id SnapshotID) error {
	final := filepath.Join(l.config.Path, l.makeFileName(id, ""))
	if err := os.Remove(final); err != nil {
		return fmt.Errorf("failed to remove snapshot %d: %v", id, err)
	}
	return nil
}

// See Librarian.
func (l *LocalLibrarian) List() (SnapshotIDs, error) {
	contents, err := ioutil.ReadDir(l.config.Path)
	if err != nil {
		return nil, fmt.Errorf("failed to read path %q: %v", l.config.Path, err)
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

// See Librarian.
func (l *LocalLibrarian) RotationEnabled() bool {
	return true
}
