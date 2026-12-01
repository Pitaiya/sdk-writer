// Package sdkwriter calculates changes to the files Pitaiya keeps in a client's
// repository. It never writes anything: Open reads a tree, the methods change
// it in memory, and Plan returns a changeset for the caller to apply.
//
//	ws, diags, err := sdkwriter.Open(fsys)
//	ws.Manifest().SetCriticality(manifest.High)
//	ws.UpsertNote(note.Spec{ID: "api", Type: note.ServiceDoc, Title: "API", Service: "payments"})
//	changes, err := ws.Plan()
package sdkwriter

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/Pitaiya/sdk-writer/changeset"
	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/manifest"
	"github.com/Pitaiya/sdk-writer/note"
	"github.com/Pitaiya/sdk-writer/owner"
)

// ManifestPath is where service.yaml lives, at the root of the repository.
const ManifestPath = "service.yaml"

var (
	// ErrManifestExists is returned by CreateManifest when service.yaml exists.
	ErrManifestExists = errors.New("service.yaml already exists")
	// ErrPathTaken is returned by UpsertNote when the file for a new document
	// already exists and is not a context document.
	ErrPathTaken = errors.New("path is taken")
)

// Workspace is a repository tree held in memory.
type Workspace struct {
	fsys     fs.FS
	manifest *manifest.Manifest
	created  bool
	notes    map[string]*note.Document // by id
	newNotes map[string]bool           // ids created since Open
	found    []diagnostic.Diagnostic   // problems met while finding the documents
}

// Open reads the tree. A missing service.yaml is not an error: Manifest then
// returns nil, and CreateManifest can add one. A service.yaml that is not YAML
// at all is an error. Context documents are found in the folder service.yaml
// names in context.docs_dir (docs by default). Every other problem comes back
// as a diagnostic.
func Open(fsys fs.FS) (*Workspace, []diagnostic.Diagnostic, error) {
	ws := &Workspace{fsys: fsys, notes: map[string]*note.Document{}, newNotes: map[string]bool{}}

	src, err := fs.ReadFile(fsys, ManifestPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, nil, fmt.Errorf("reading %s: %w", ManifestPath, err)
	default:
		m, err := manifest.Parse(ManifestPath, src)
		if err != nil {
			return nil, nil, err
		}
		ws.manifest = m
	}

	if err := ws.discover(); err != nil {
		return nil, nil, err
	}
	return ws, ws.Validate(), nil
}

// docsDir is the folder of the context documents.
func (w *Workspace) docsDir() string {
	if w.manifest != nil {
		if dir, _ := w.manifest.DocsDir(); fs.ValidPath(dir) && dir != "." {
			return dir
		}
	}
	return manifest.DefaultDocsDir
}

func (w *Workspace) discover() error {
	root := w.docsDir()
	err := fs.WalkDir(w.fsys, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == root && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if e.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		src, err := fs.ReadFile(w.fsys, p)
		if err != nil {
			return err
		}
		doc, err := note.Parse(p, src)
		switch {
		case errors.Is(err, note.ErrNoFrontmatter):
			return nil // plain documentation
		case err != nil:
			w.found = append(w.found, diagnostic.Diagnostic{Path: p, Severity: diagnostic.Warning, Message: "not read as a context document: " + err.Error()})
			return nil
		case !doc.IsContext():
			return nil
		}
		if first, dup := w.notes[doc.ID()]; dup {
			w.found = append(w.found, diagnostic.Diagnostic{
				Path: p, Severity: diagnostic.Error,
				Message: fmt.Sprintf("document id %q is already used by %s", doc.ID(), first.Path()),
			})
			return nil
		}
		w.notes[doc.ID()] = doc
		return nil
	})
	if err != nil {
		return fmt.Errorf("reading %s: %w", root, err)
	}
	return nil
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

// Notes lists the context documents, sorted by path.
func (w *Workspace) Notes() []*note.Document {
	out := make([]*note.Document, 0, len(w.notes))
	for _, doc := range w.notes {
		out = append(out, doc)
	}
	slices.SortFunc(out, func(a, b *note.Document) int { return strings.Compare(a.Path(), b.Path()) })
	return out
}

// Note returns the document with the given id, or nil.
func (w *Workspace) Note(id string) *note.Document { return w.notes[id] }

// UpsertNote creates the document, in the docs folder as <id>.md, or applies the
// fields of spec to the existing one.
//
// A new document is refused when it would be invalid, including when its service
// is not the one in service.yaml or its interface is not declared there. On an
// existing document the id, type, service and interface cannot change, and neither
// can the text (Spec.Body is refused); the other
// fields follow the ownership rule (missing fields are filled in, a different
// value needs owner.Override) and links are added. The change is all or nothing.
func (w *Workspace) UpsertNote(spec note.Spec, opts ...owner.Option) (*note.Document, error) {
	if existing, ok := w.notes[spec.ID]; ok {
		return w.updateNote(existing, spec, opts)
	}

	p := path.Join(w.docsDir(), spec.ID+".md")
	if _, err := fs.Stat(w.fsys, p); err == nil {
		return nil, fmt.Errorf("%w: %s exists and is not a context document", ErrPathTaken, p)
	}
	doc, err := note.New(p, spec)
	if err != nil {
		return nil, err
	}
	for _, d := range w.crossCheck(doc) {
		if d.Severity == diagnostic.Error {
			return nil, fmt.Errorf("%w: %s", note.ErrInvalid, d.Message)
		}
	}
	w.notes[spec.ID] = doc
	w.newNotes[spec.ID] = true
	return doc, nil
}

func (w *Workspace) updateNote(doc *note.Document, spec note.Spec, opts []owner.Option) (*note.Document, error) {
	switch {
	case spec.Type != doc.Type():
		return nil, fmt.Errorf("%w: the type of %q cannot change", note.ErrInvalid, doc.ID())
	case spec.Service != doc.Service():
		return nil, fmt.Errorf("%w: the service of %q cannot change", note.ErrInvalid, doc.ID())
	case spec.Body != "":
		return nil, fmt.Errorf("%w: the text of %q belongs to people and is not changed", note.ErrInvalid, doc.ID())
	case spec.Interface != "" && spec.Interface != doc.InterfaceName(),
		spec.Direction != "" && spec.Direction != doc.Direction():
		return nil, fmt.Errorf("%w: the interface of %q cannot change", note.ErrInvalid, doc.ID())
	}

	work := doc.Clone()
	steps := []func() error{}
	if spec.Title != "" {
		steps = append(steps, func() error { return work.SetTitle(spec.Title, opts...) })
	}
	if spec.Status != "" {
		steps = append(steps, func() error { return work.SetStatus(spec.Status, opts...) })
	}
	if len(spec.Tags) > 0 {
		steps = append(steps, func() error { return work.SetTags(spec.Tags, opts...) })
	}
	if len(spec.Owners) > 0 {
		steps = append(steps, func() error { return work.SetOwners(spec.Owners, opts...) })
	}
	if len(spec.Alerts) > 0 {
		steps = append(steps, func() error { return work.SetAlerts(spec.Alerts, opts...) })
	}
	if spec.SpecPath != "" {
		steps = append(steps, func() error { return work.SetSpec(spec.SpecPath, opts...) })
	}
	for _, relation := range slices.Sorted(mapKeys(spec.Links)) {
		for _, target := range spec.Links[relation] {
			steps = append(steps, func() error { return work.AddLink(relation, target) })
		}
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	w.notes[doc.ID()] = work
	return work, nil
}

func mapKeys(m map[string][]string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// crossCheck runs the checks of a document that need the rest of the repository.
func (w *Workspace) crossCheck(doc *note.Document) []diagnostic.Diagnostic {
	var out []diagnostic.Diagnostic
	add := func(sev diagnostic.Severity, msg string) {
		out = append(out, diagnostic.Diagnostic{Path: doc.Path(), Severity: sev, Message: msg})
	}

	if w.manifest != nil {
		if doc.Service() != w.manifest.ID() {
			add(diagnostic.Error, fmt.Sprintf("service %q does not match the id of service.yaml (%q)", doc.Service(), w.manifest.ID()))
		}
		if doc.Type() == note.InterfaceDoc {
			declared := slices.ContainsFunc(w.manifest.Interfaces(), func(i manifest.Interface) bool { return i.Name == doc.InterfaceName() })
			if !declared {
				add(diagnostic.Error, fmt.Sprintf("service.yaml declares no interface named %q", doc.InterfaceName()))
			}
		}
	}
	if spec := doc.Spec(); spec != "" && fs.ValidPath(spec) {
		if _, err := fs.Stat(w.fsys, spec); err != nil {
			add(diagnostic.Warning, fmt.Sprintf("spec file %s does not exist", spec))
		}
	}
	return out
}

// Validate reports the problems of every file in the workspace.
func (w *Workspace) Validate() []diagnostic.Diagnostic {
	var out []diagnostic.Diagnostic
	if w.manifest != nil {
		out = append(out, w.manifest.Validate()...)
	}
	out = append(out, w.found...)
	for _, doc := range w.Notes() {
		out = append(out, doc.Validate()...)
		out = append(out, w.crossCheck(doc)...)
	}
	return out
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
	for _, doc := range w.Notes() {
		if !doc.Modified() {
			continue
		}
		op := changeset.Update
		if w.newNotes[doc.ID()] {
			op = changeset.Create
		}
		out.Files = append(out.Files, changeset.FileChange{Path: doc.Path(), Op: op, Content: doc.Bytes()})
	}
	slices.SortFunc(out.Files, func(a, b changeset.FileChange) int { return strings.Compare(a.Path, b.Path) })
	return out, out.Validate()
}
