// Package sdkwriter calculates changes to the files Pitaiya keeps in a client's
// repository. It never writes anything: Open reads a tree, the methods change
// it in memory, and Plan returns a changeset for the caller to apply.
//
//	ws, diags, err := sdkwriter.Open(fsys)
//	ws.Manifest().SetCriticality(manifest.High)
//	changes, err := ws.Plan()
package sdkwriter

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/Pitaiya/sdk-writer/changeset"
	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/manifest"
)

// ManifestPath is where service.yaml lives, at the root of the repository.
const ManifestPath = "service.yaml"

// ErrManifestExists is returned by CreateManifest when service.yaml exists.
var ErrManifestExists = errors.New("service.yaml already exists")

// Workspace is a repository tree held in memory.
type Workspace struct {
	manifest *manifest.Manifest
	created  bool
}

// Open reads the tree. A missing service.yaml is not an error: Manifest then
// returns nil, and CreateManifest can add one. A file that is not YAML at all
// is an error. Every other problem comes back as a diagnostic.
func Open(fsys fs.FS) (*Workspace, []diagnostic.Diagnostic, error) {
	ws := &Workspace{}

	src, err := fs.ReadFile(fsys, ManifestPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ws, nil, nil
	case err != nil:
		return nil, nil, fmt.Errorf("reading %s: %w", ManifestPath, err)
	}

	m, err := manifest.Parse(ManifestPath, src)
	if err != nil {
		return nil, nil, err
	}
	ws.manifest = m
	return ws, ws.Validate(), nil
}

// Manifest is the repository's service.yaml, or nil when there is none.
func (w *Workspace) Manifest() *manifest.Manifest { return w.manifest }

// CreateManifest adds a service.yaml built from spec.
func (w *Workspace) CreateManifest(spec manifest.Spec) error {
	if w.manifest != nil {
		return ErrManifestExists
	}
	m, err := manifest.New(ManifestPath, spec)
	if err != nil {
		return err
	}
	w.manifest = m
	w.created = true
	return nil
}

// Validate reports the problems of every file in the workspace.
func (w *Workspace) Validate() []diagnostic.Diagnostic {
	if w.manifest == nil {
		return nil
	}
	return w.manifest.Validate()
}

// Plan returns what changed since Open, sorted by path. Nothing changed gives
// an empty changeset, and calling Plan again gives the same result.
func (w *Workspace) Plan() (changeset.ChangeSet, error) {
	var out changeset.ChangeSet
	if w.manifest != nil && w.manifest.Modified() {
		op := changeset.Update
		if w.created {
			op = changeset.Create
		}
		out.Files = append(out.Files, changeset.FileChange{Path: ManifestPath, Op: op, Content: w.manifest.Bytes()})
	}
	return out, out.Validate()
}
