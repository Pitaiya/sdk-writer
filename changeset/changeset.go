// Package changeset is what the library hands back: the files to create,
// update or delete. The library never writes them. The caller applies them,
// for example by opening a pull request, or with ApplyDir on a local folder.
package changeset

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

// Op is what to do with a file.
type Op string

const (
	Create Op = "create"
	Update Op = "update"
	Delete Op = "delete"
)

// FileChange is one change. Path is slash-separated and relative to the root
// of the repository. Content is empty for Delete.
type FileChange struct {
	Path    string
	Op      Op
	Content []byte
}

// ChangeSet is an ordered list of changes, sorted by path.
type ChangeSet struct {
	Files []FileChange
}

// Empty reports whether there is nothing to do.
func (c ChangeSet) Empty() bool { return len(c.Files) == 0 }

// ErrInvalidPath is returned for a path that is absolute, climbs out of the
// root or is not a clean slash-separated path.
var ErrInvalidPath = errors.New("invalid path")

// Validate checks every path and operation without touching the disk.
func (c ChangeSet) Validate() error {
	for _, f := range c.Files {
		// fs.ValidPath already rejects absolute, unclean and ".." paths.
		if !fs.ValidPath(f.Path) || f.Path == "." || strings.Contains(f.Path, `\`) {
			return fmt.Errorf("%w: %q", ErrInvalidPath, f.Path)
		}
		switch f.Op {
		case Create, Update, Delete:
		default:
			return fmt.Errorf("unknown operation %q for %s", f.Op, f.Path)
		}
	}
	return nil
}

// ApplyDir writes the changes under dir. It is meant for tests and local use.
// All paths are checked before anything is written, and the writes cannot
// leave dir, even through symbolic links.
func ApplyDir(dir string, c ChangeSet) error {
	if err := c.Validate(); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	for _, f := range c.Files {
		if f.Op == Delete {
			if err := root.Remove(f.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		if parent := path.Dir(f.Path); parent != "." {
			if err := root.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		if err := root.WriteFile(f.Path, f.Content, 0o644); err != nil {
			return err
		}
	}
	return nil
}
