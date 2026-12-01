// Package note reads, changes and creates the context documents: Markdown files
// whose frontmatter follows docs/frontmatter.md.
//
// In this version the text of a document belongs to people. The library only
// edits the frontmatter, by splicing text, so comments, blank lines and the
// whole body are preserved byte for byte. The ownership rule of package owner
// applies to every field, with one extension: links only grow, so AddLink
// needs no Override.
package note

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/internal/yamlx"
	"github.com/Pitaiya/sdk-writer/owner"
)

// SupportedVersion is the newest schema_version this library writes.
const SupportedVersion = 1

var (
	// ErrNoFrontmatter means the file does not start with a frontmatter block,
	// so it is plain documentation and not one of ours.
	ErrNoFrontmatter = errors.New("no frontmatter")
	// ErrUnclosed means the frontmatter block never ends.
	ErrUnclosed = errors.New("frontmatter is not closed")
	// ErrInvalid is returned when a value would make the field invalid.
	ErrInvalid = errors.New("invalid value")
	// ErrUnsupportedVersion is returned when changing a document written for a
	// newer schema_version than this library knows.
	ErrUnsupportedVersion = errors.New("unsupported schema_version")
)

// Type is the kind of a document.
type Type string

const (
	ServiceDoc   Type = "service"
	Runbook      Type = "runbook"
	InterfaceDoc Type = "interface"
)

// Status is where a document is in its life.
type Status string

const (
	Draft      Status = "draft"
	Active     Status = "active"
	Deprecated Status = "deprecated"
)

// Direction says whether a service exposes an interface or consumes it.
type Direction string

const (
	Exposes  Direction = "exposes"
	Consumes Direction = "consumes"
)

var (
	idPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	refPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*(:[a-z][a-z0-9-]*)?$`)

	types      = []Type{ServiceDoc, Runbook, InterfaceDoc}
	statuses   = []Status{Draft, Active, Deprecated}
	directions = []Direction{Exposes, Consumes}
	relations  = []string{"documents", "depends_on", "affects"}

	common = []string{"schema_version", "id", "type", "title", "service", "tags", "owners", "status", "links"}
	extra  = map[Type][]string{
		ServiceDoc:   nil,
		Runbook:      {"alerts"},
		InterfaceDoc: {"interface", "direction", "spec"},
	}
)

// Spec describes a new document. Alerts is for a runbook; Interface, Direction
// and SpecPath are for an interface document.
type Spec struct {
	ID        string
	Type      Type
	Title     string
	Service   string
	Status    Status
	Tags      []string
	Owners    []string
	Links     map[string][]string
	Alerts    []string
	Interface string
	Direction Direction
	SpecPath  string
}

// Document is one context document held in memory.
type Document struct {
	path     string
	head     string // the opening "---" line
	fm       *yamlx.Doc
	tail     string // the closing "---" line and the body
	modified bool
	readOnly bool
}

// Parse reads src. It returns ErrNoFrontmatter for a file that is not one of
// ours and an error when the frontmatter is unclosed or not YAML.
func Parse(path string, src []byte) (*Document, error) {
	lines := strings.SplitAfter(string(src), "\n")
	if strings.TrimRight(lines[0], "\r\n") != "---" {
		return nil, ErrNoFrontmatter
	}
	closing := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], "\r\n") == "---" {
			closing = i
			break
		}
	}
	if closing < 0 {
		return nil, fmt.Errorf("%s: %w", path, ErrUnclosed)
	}
	fm, err := yamlx.Parse([]byte(strings.Join(lines[1:closing], "")))
	if err != nil {
		return nil, fmt.Errorf("%s: frontmatter: %w", path, err)
	}
	d := &Document{path: path, head: lines[0], fm: fm, tail: strings.Join(lines[closing:], "")}
	if v, ok := d.schemaVersion(); ok && v > SupportedVersion {
		d.readOnly = true
	}
	return d, nil
}

// New builds a document from spec, with the frontmatter keys in a fixed order
// and a title heading as the body.
func New(path string, spec Spec) (*Document, error) {
	if err := checkSpec(spec); err != nil {
		return nil, err
	}
	fm, err := yamlx.Parse(nil)
	if err != nil {
		return nil, err
	}
	fields := []struct {
		key   string
		value any
		skip  bool
	}{
		{"schema_version", SupportedVersion, false},
		{"id", spec.ID, false},
		{"type", string(spec.Type), false},
		{"title", spec.Title, false},
		{"service", spec.Service, false},
		{"alerts", spec.Alerts, spec.Type != Runbook},
		{"interface", spec.Interface, spec.Type != InterfaceDoc},
		{"direction", string(spec.Direction), spec.Type != InterfaceDoc},
		{"spec", spec.SpecPath, spec.Type != InterfaceDoc || spec.SpecPath == ""},
		{"status", string(spec.Status), spec.Status == ""},
		{"tags", spec.Tags, len(spec.Tags) == 0},
		{"owners", spec.Owners, len(spec.Owners) == 0},
		{"links", spec.Links, len(spec.Links) == 0},
	}
	for _, f := range fields {
		if f.skip {
			continue
		}
		if err := fm.Set(f.key, f.value); err != nil {
			return nil, err
		}
	}
	return &Document{
		path: path, head: "---\n", fm: fm,
		tail: "---\n\n# " + spec.Title + "\n", modified: true,
	}, nil
}

func checkSpec(s Spec) error {
	switch {
	case !idPattern.MatchString(s.ID):
		return fmt.Errorf("%w: id %q must be kebab-case", ErrInvalid, s.ID)
	case !slices.Contains(types, s.Type):
		return fmt.Errorf("%w: type %q must be service, runbook or interface", ErrInvalid, s.Type)
	case strings.TrimSpace(s.Title) == "" || strings.ContainsAny(s.Title, "\r\n"):
		return fmt.Errorf("%w: title must be a single non-empty line", ErrInvalid)
	case !idPattern.MatchString(s.Service):
		return fmt.Errorf("%w: service %q must be kebab-case", ErrInvalid, s.Service)
	}
	if s.Status != "" && !slices.Contains(statuses, s.Status) {
		return fmt.Errorf("%w: status %q must be draft, active or deprecated", ErrInvalid, s.Status)
	}
	if err := checkLinks(s.Links); err != nil {
		return err
	}
	switch s.Type {
	case Runbook:
		if len(s.Alerts) == 0 || slices.Contains(s.Alerts, "") {
			return fmt.Errorf("%w: a runbook needs the names of the alerts it handles", ErrInvalid)
		}
	case InterfaceDoc:
		if s.Interface == "" || !slices.Contains(directions, s.Direction) {
			return fmt.Errorf("%w: an interface document needs interface and direction (exposes or consumes)", ErrInvalid)
		}
		if s.SpecPath != "" {
			return checkSpecPath(s.SpecPath)
		}
	}
	return nil
}

func checkLinks(links map[string][]string) error {
	for relation, targets := range links {
		if !slices.Contains(relations, relation) {
			return fmt.Errorf("%w: relation %q must be documents, depends_on or affects", ErrInvalid, relation)
		}
		for _, target := range targets {
			if !refPattern.MatchString(target) {
				return fmt.Errorf("%w: link target %q must be an id or service:document", ErrInvalid, target)
			}
		}
	}
	return nil
}

func checkSpecPath(p string) error {
	if p == "." || !fs.ValidPath(p) || strings.Contains(p, `\`) {
		return fmt.Errorf("%w: spec %q must be a relative path inside the repository", ErrInvalid, p)
	}
	return nil
}

// line is the 1-based line of a frontmatter key in the file, or 0 when the key
// is absent. The frontmatter starts after the opening fence.
func (d *Document) line(key string) int {
	n := d.fm.Line(key)
	if n == 0 {
		return 0
	}
	return n + strings.Count(d.head, "\n")
}

// Path is the file's path in the repository.
func (d *Document) Path() string { return d.path }

// Bytes is the current text of the file.
func (d *Document) Bytes() []byte { return []byte(d.head + string(d.fm.Bytes()) + d.tail) }

// Modified reports whether a change touched the file.
func (d *Document) Modified() bool { return d.modified }

// ReadOnly reports that the document was written for a newer schema_version.
func (d *Document) ReadOnly() bool { return d.readOnly }

// IsContext reports whether the frontmatter has an id and a type, which is what
// makes a Markdown file one of ours.
func (d *Document) IsContext() bool { return d.fm.Has("id") && d.fm.Has("type") }

func (d *Document) text(key string) string {
	var v string
	if d.fm.Has(key) {
		_ = d.fm.Decode(key, &v)
	}
	return v
}

func (d *Document) list(key string) []string {
	var v []string
	if d.fm.Has(key) {
		_ = d.fm.Decode(key, &v)
	}
	return v
}

func (d *Document) schemaVersion() (int, bool) {
	var v int
	if !d.fm.Has("schema_version") || d.fm.Decode("schema_version", &v) != nil {
		return 0, false
	}
	return v, true
}

// ID is the document id.
func (d *Document) ID() string { return d.text("id") }

// Type is service, runbook or interface.
func (d *Document) Type() Type { return Type(d.text("type")) }

// Title is the document title.
func (d *Document) Title() string { return d.text("title") }

// Service is the id of the service the document belongs to.
func (d *Document) Service() string { return d.text("service") }

// Status defaults to active.
func (d *Document) Status() Status {
	if s := d.text("status"); s != "" {
		return Status(s)
	}
	return Active
}

// Tags are free labels.
func (d *Document) Tags() []string { return d.list("tags") }

// Owners are free strings: names, e-mails or GitHub handles.
func (d *Document) Owners() []string { return d.list("owners") }

// Alerts are the names of the alerts a runbook handles.
func (d *Document) Alerts() []string { return d.list("alerts") }

// InterfaceName is the entry of `interfaces` in service.yaml that an interface
// document describes.
func (d *Document) InterfaceName() string { return d.text("interface") }

// Direction is exposes or consumes.
func (d *Document) Direction() Direction { return Direction(d.text("direction")) }

// Spec is the path of the interface's specification file.
func (d *Document) Spec() string { return d.text("spec") }

// Links maps each relation to its targets.
func (d *Document) Links() map[string][]string {
	var v map[string][]string
	if d.fm.Has("links") {
		_ = d.fm.Decode("links", &v)
	}
	return v
}

// SetTitle writes the title.
func (d *Document) SetTitle(title string, opts ...owner.Option) error {
	if strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") {
		return fmt.Errorf("%w: title must be a single non-empty line", ErrInvalid)
	}
	return d.write("title", title, opts)
}

// SetStatus writes the status.
func (d *Document) SetStatus(status Status, opts ...owner.Option) error {
	if !slices.Contains(statuses, status) {
		return fmt.Errorf("%w: status %q must be draft, active or deprecated", ErrInvalid, status)
	}
	return d.write("status", string(status), opts)
}

// SetTags writes the tags.
func (d *Document) SetTags(tags []string, opts ...owner.Option) error {
	return d.write("tags", nonNil(tags), opts)
}

// SetOwners writes the owners.
func (d *Document) SetOwners(owners []string, opts ...owner.Option) error {
	return d.write("owners", nonNil(owners), opts)
}

// SetAlerts writes the alerts of a runbook, which must not be empty.
func (d *Document) SetAlerts(alerts []string, opts ...owner.Option) error {
	if len(alerts) == 0 || slices.Contains(alerts, "") {
		return fmt.Errorf("%w: a runbook needs the names of the alerts it handles", ErrInvalid)
	}
	return d.write("alerts", alerts, opts)
}

// SetSpec writes the path of the interface's specification file.
func (d *Document) SetSpec(path string, opts ...owner.Option) error {
	if err := checkSpecPath(path); err != nil {
		return err
	}
	return d.write("spec", path, opts)
}

// AddLink adds a target to a relation. Links only grow, so this needs no
// Override; adding what is already there changes nothing.
func (d *Document) AddLink(relation, target string) error {
	links := map[string][]string{relation: {target}}
	if err := checkLinks(links); err != nil {
		return err
	}
	if d.readOnly {
		return ErrUnsupportedVersion
	}
	current := d.Links()
	if d.fm.Has("links") && current == nil {
		return fmt.Errorf("%w: links must be a mapping of relation to targets", ErrInvalid)
	}
	if slices.Contains(current[relation], target) {
		return nil
	}
	if current == nil {
		current = map[string][]string{}
	}
	current[relation] = append(current[relation], target)
	return d.set("links", current)
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func (d *Document) write(key string, value any, opts []owner.Option) error {
	if d.readOnly {
		return ErrUnsupportedVersion
	}
	if d.fm.Has(key) {
		if d.fm.Same(key, value) {
			return nil
		}
		if !owner.Overrides(opts) {
			return owner.Refuse(key)
		}
	}
	return d.set(key, value)
}

func (d *Document) set(key string, value any) error {
	if err := d.fm.Set(key, value); err != nil {
		return err
	}
	d.modified = true
	return nil
}

// Validate checks the document by itself. The checks that need the rest of the
// repository (the service id, the interface in service.yaml, the spec file) are
// done by the workspace. It never fails: every problem is a diagnostic.
func (d *Document) Validate() []diagnostic.Diagnostic {
	var out []diagnostic.Diagnostic
	bad := func(key, msg string) {
		out = append(out, diagnostic.Diagnostic{Path: d.path, Line: d.line(key), Severity: diagnostic.Error, Message: msg})
	}

	d.validateCommon(bad)
	switch d.Type() {
	case Runbook:
		if !d.fm.Has("alerts") || len(d.Alerts()) == 0 {
			bad("alerts", "a runbook needs alerts, the names of the alerts it handles")
		}
	case InterfaceDoc:
		if d.InterfaceName() == "" {
			bad("interface", "an interface document needs interface, the name of an entry in service.yaml")
		}
		if !slices.Contains(directions, d.Direction()) {
			bad("direction", "direction must be exposes or consumes")
		}
		if d.fm.Has("spec") {
			if err := checkSpecPath(d.Spec()); err != nil {
				bad("spec", err.Error())
			}
		}
	}

	known := slices.Concat(common, extra[d.Type()])
	for _, key := range d.fm.Keys() {
		if !slices.Contains(known, key) {
			out = append(out, diagnostic.Diagnostic{
				Path: d.path, Line: d.line(key), Severity: diagnostic.Warning,
				Message: fmt.Sprintf("unknown field %q is kept as is", key),
			})
		}
	}
	return out
}

func (d *Document) validateCommon(bad func(key, msg string)) {
	switch v, ok := d.schemaVersion(); {
	case !d.fm.Has("schema_version"):
		bad("schema_version", "schema_version is required")
	case !ok:
		bad("schema_version", "schema_version must be an integer")
	case v > SupportedVersion:
		bad("schema_version", fmt.Sprintf("schema_version %d is newer than the supported %d; the document is read-only", v, SupportedVersion))
	case v < 1:
		bad("schema_version", "schema_version must be 1 or more")
	}
	if !idPattern.MatchString(d.ID()) {
		bad("id", "id must be kebab-case")
	}
	if !slices.Contains(types, d.Type()) {
		bad("type", "type must be service, runbook or interface")
	}
	if strings.TrimSpace(d.Title()) == "" {
		bad("title", "title is required")
	}
	if !idPattern.MatchString(d.Service()) {
		bad("service", "service is required and must be a service id")
	}
	for _, key := range []string{"tags", "owners"} {
		var v []string
		if d.fm.Has(key) && d.fm.Decode(key, &v) != nil {
			bad(key, key+" must be a list of strings")
		}
	}
	if d.fm.Has("status") && !slices.Contains(statuses, Status(d.text("status"))) {
		bad("status", "status must be draft, active or deprecated")
	}
	if d.fm.Has("links") {
		var links map[string][]string
		if err := d.fm.Decode("links", &links); err != nil {
			bad("links", "links must be a mapping of relation to a list of targets")
		} else if err := checkLinks(links); err != nil {
			bad("links", err.Error())
		}
	}
}

// Clone returns an independent copy, so a group of changes can be tried and
// dropped as a whole.
func (d *Document) Clone() *Document {
	fm, err := yamlx.Parse(d.fm.Bytes())
	if err != nil { // the bytes were parsed before, so this cannot happen
		panic(err)
	}
	c := *d
	c.fm = fm
	return &c
}
