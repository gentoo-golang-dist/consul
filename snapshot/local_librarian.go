//go:build consulent

package snapshot

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/rboyer/safeio"

	"github.com/hashicorp/go-hclog"
)

// LocalLibrarianConfig configures a local librarian.
type LocalLibrarianConfig struct {
	// Path is the local directory to use for snapshots.
	Path string
	// LastUpdatedBy keeps track of the source of the last update to this config.
	LastUpdatedBy string
}

// LocalLibrarian stores snapshots in a local directory.
type LocalLibrarian struct {
	// config is the configuration of the librarian as given at create time.
	config *LocalLibrarianConfig

	logger hclog.Logger
}

// NewLocalLibrarian returns a new local librarian for the given path.
func NewLocalLibrarian(config *LocalLibrarianConfig, logger hclog.Logger) (*LocalLibrarian, error) {
	var err error
	config.Path, err = filepath.Abs(config.Path)
	if err != nil {
		return nil, fmt.Errorf("Error parsing snapshot-path: %v", err)
	}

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
	return &LocalLibrarian{config, logger.Named("local-librarian")}, nil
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
func (l *LocalLibrarian) Create(id SnapshotID, scratchSrc *os.File) error {
	localName := filepath.Join(l.config.Path, l.makeFileName(id, ""))
	localFile, err := safeio.OpenFile(localName, 0600)
	if err != nil {
		return err
	}
	defer localFile.Close()

	_, err = io.Copy(localFile, scratchSrc)
	if err != nil {
		return err
	}

	if err = localFile.Commit(); err != nil {
		return err
	}

	l.logger.Trace("snapshot written", "id", id, "path", localName)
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
	contents, err := os.ReadDir(l.config.Path)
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

func (l *LocalLibrarian) String() string {
	return fmt.Sprintf("Local -> Path: %q", l.config.Path)
}
