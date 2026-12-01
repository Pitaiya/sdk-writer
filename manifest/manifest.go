// Package manifest reads and changes a repository's service.yaml.
//
// Reading is tolerant: problems come back as diagnostics, never as errors, and
// unknown fields are kept. Writing follows two rules:
//
//   - Every field belongs to the user. A setter may fill in a field that is
//     missing and may repeat the value that is already there, but replacing a
//     different value fails with ErrHumanOwned unless the caller passes
//     Override, which is for changes the user asked for.
//   - A setter refuses only what its own change would invalidate. Problems
//     that were already in the file do not block it.
//
// Edits splice the text of the file, so comments, blank lines and key order are
// preserved.
package manifest

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/internal/yamlx"
)

// SupportedVersion is the newest schema_version this library writes.
const SupportedVersion = 1

// DefaultDocsDir is where documents live when service.yaml does not say.
const DefaultDocsDir = "docs"

var (
	// ErrHumanOwned is returned when a change would replace a value the user
	// declared. Pass Override when the user asked for the change.
	ErrHumanOwned = errors.New("field is declared by the user")
	// ErrUnsupportedVersion is returned when changing a file written for a
	// newer schema_version than this library knows.
	ErrUnsupportedVersion = errors.New("unsupported schema_version")
	// ErrInvalid is returned when a value would make the field invalid.
	ErrInvalid = errors.New("invalid value")
)

// Level is a service's criticality.
type Level string

const (
	Low      Level = "low"
	Medium   Level = "medium"
	High     Level = "high"
	Critical Level = "critical"
)

// Interface is an entry of `interfaces`.
type Interface struct {
	Name     string `yaml:"name"`
	Protocol string `yaml:"protocol"`
}

// Spec describes a new service.yaml. DocsDir and Criticality are optional.
type Spec struct {
	ID           string
	Kind         string
	Summary      string
	Stack        []string
	Interfaces   []Interface
	Dependencies []string
	Criticality  Level
	DocsDir      string
}

var (
	idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	kinds     = []string{"service", "worker", "app", "contracts"}
	levels    = []Level{Low, Medium, High, Critical}
	// scanners belongs to the parrot, which reads it from this file.
	known = []string{"schema_version", "id", "kind", "summary", "stack", "interfaces", "dependencies", "criticality", "context", "scanners"}
)

// Option adjusts a setter.
type Option func(*options)

type options struct{ override bool }

// Override lets a setter replace a value the user declared. Use it only for a
// change the user asked for.
func Override() Option { return func(o *options) { o.override = true } }

// Manifest is a service.yaml held in memory.
type Manifest struct {
	path     string
	doc      *yamlx.Doc
	modified bool
	readOnly bool
}

// Parse reads src. It fails only when the file is not YAML or its top level is
// not a mapping. Everything else is reported by Validate.
func Parse(path string, src []byte) (*Manifest, error) {
	doc, err := yamlx.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m := &Manifest{path: path, doc: doc}
	if v, ok := m.schemaVersion(); ok && v > SupportedVersion {
		m.readOnly = true
	}
	return m, nil
}

// New builds a service.yaml from spec, in a fixed key order.
func New(path string, spec Spec) (*Manifest, error) {
	if err := checkSpec(spec); err != nil {
		return nil, err
	}
	doc, err := yamlx.Parse(nil)
	if err != nil {
		return nil, err
	}
	m := &Manifest{path: path, doc: doc, modified: true}

	stack := spec.Stack
	if stack == nil {
		stack = []string{}
	}
	fields := []struct {
		key   string
		value any
		skip  bool
	}{
		{"schema_version", SupportedVersion, false},
		{"id", spec.ID, false},
		{"kind", spec.Kind, false},
		{"summary", spec.Summary, false},
		{"stack", stack, false},
		{"interfaces", spec.Interfaces, len(spec.Interfaces) == 0},
		{"dependencies", spec.Dependencies, len(spec.Dependencies) == 0},
		{"criticality", string(spec.Criticality), spec.Criticality == ""},
		{"context", map[string]any{"docs_dir": spec.DocsDir}, spec.DocsDir == ""},
	}
	for _, f := range fields {
		if f.skip {
			continue
		}
		if err := doc.Set(f.key, f.value); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func checkSpec(s Spec) error {
	switch {
	case !idPattern.MatchString(s.ID):
		return fmt.Errorf("%w: id %q must be kebab-case", ErrInvalid, s.ID)
	case !slices.Contains(kinds, s.Kind):
		return fmt.Errorf("%w: kind %q must be one of %s", ErrInvalid, s.Kind, strings.Join(kinds, ", "))
	case strings.TrimSpace(s.Summary) == "":
		return fmt.Errorf("%w: summary must not be empty", ErrInvalid)
	}
	if err := checkDependencies(s.Dependencies); err != nil {
		return err
	}
	if s.Criticality != "" {
		if err := checkLevel(s.Criticality); err != nil {
			return err
		}
	}
	if s.DocsDir != "" {
		return checkDocsDir(s.DocsDir)
	}
	return nil
}

func checkLevel(l Level) error {
	if !slices.Contains(levels, l) {
		return fmt.Errorf("%w: criticality %q must be one of low, medium, high, critical", ErrInvalid, l)
	}
	return nil
}

func checkDependencies(ids []string) error {
	seen := map[string]bool{}
	for _, id := range ids {
		if !idPattern.MatchString(id) {
			return fmt.Errorf("%w: dependency %q must be kebab-case", ErrInvalid, id)
		}
		if seen[id] {
			return fmt.Errorf("%w: dependency %q is listed twice", ErrInvalid, id)
		}
		seen[id] = true
	}
	return nil
}

func checkDocsDir(dir string) error {
	if dir == "." || !fs.ValidPath(dir) || strings.Contains(dir, `\`) {
		return fmt.Errorf("%w: docs_dir %q must be a relative path inside the repository", ErrInvalid, dir)
	}
	return nil
}

// Path is the file's path in the repository.
func (m *Manifest) Path() string { return m.path }

// Bytes is the current text of the file.
func (m *Manifest) Bytes() []byte { return m.doc.Bytes() }

// Modified reports whether a setter changed the file.
func (m *Manifest) Modified() bool { return m.modified }

// ReadOnly reports that the file was written for a newer schema_version, so
// every setter will fail with ErrUnsupportedVersion.
func (m *Manifest) ReadOnly() bool { return m.readOnly }

func (m *Manifest) text(key string) string {
	var v string
	if m.doc.Has(key) {
		_ = m.doc.Decode(key, &v)
	}
	return v
}

func (m *Manifest) list(key string) []string {
	var v []string
	if m.doc.Has(key) {
		_ = m.doc.Decode(key, &v)
	}
	return v
}

func (m *Manifest) schemaVersion() (int, bool) {
	var v int
	if !m.doc.Has("schema_version") || m.doc.Decode("schema_version", &v) != nil {
		return 0, false
	}
	return v, true
}

// ID is the service id.
func (m *Manifest) ID() string { return m.text("id") }

// Kind is service, worker, app or contracts.
func (m *Manifest) Kind() string { return m.text("kind") }

// Summary is the service's responsibility in one sentence.
func (m *Manifest) Summary() string { return m.text("summary") }

// Stack lists the main languages and frameworks.
func (m *Manifest) Stack() []string { return m.list("stack") }

// Dependencies lists the ids of the direct dependencies.
func (m *Manifest) Dependencies() []string { return m.list("dependencies") }

// Interfaces lists the declared interfaces.
func (m *Manifest) Interfaces() []Interface {
	var v []Interface
	if m.doc.Has("interfaces") {
		_ = m.doc.Decode("interfaces", &v)
	}
	return v
}

// Criticality is the declared level, and false when none is declared.
func (m *Manifest) Criticality() (Level, bool) {
	v := m.text("criticality")
	return Level(v), v != ""
}

// DocsDir is where the context documents live and whether the file declares
// it. Without a declaration it is DefaultDocsDir.
func (m *Manifest) DocsDir() (string, bool) {
	var ctx map[string]any
	if m.doc.Has("context") {
		_ = m.doc.Decode("context", &ctx)
	}
	if dir, ok := ctx["docs_dir"].(string); ok && dir != "" {
		return dir, true
	}
	return DefaultDocsDir, false
}

// SetSummary writes the summary.
func (m *Manifest) SetSummary(summary string, opts ...Option) error {
	if strings.TrimSpace(summary) == "" {
		return fmt.Errorf("%w: summary must not be empty", ErrInvalid)
	}
	return m.write("summary", summary, opts)
}

// SetStack writes the stack.
func (m *Manifest) SetStack(stack []string, opts ...Option) error {
	if stack == nil {
		stack = []string{}
	}
	return m.write("stack", stack, opts)
}

// SetDependencies writes the dependencies, keeping the given order.
func (m *Manifest) SetDependencies(ids []string, opts ...Option) error {
	if err := checkDependencies(ids); err != nil {
		return err
	}
	if ids == nil {
		ids = []string{}
	}
	return m.write("dependencies", ids, opts)
}

// SetCriticality writes the declared criticality.
func (m *Manifest) SetCriticality(level Level, opts ...Option) error {
	if err := checkLevel(level); err != nil {
		return err
	}
	return m.write("criticality", string(level), opts)
}

// SetDocsDir writes context.docs_dir and keeps the other keys under context.
func (m *Manifest) SetDocsDir(dir string, opts ...Option) error {
	if err := checkDocsDir(dir); err != nil {
		return err
	}
	if err := m.guard(); err != nil {
		return err
	}
	var ctx map[string]any
	if m.doc.Has("context") {
		if err := m.doc.Decode("context", &ctx); err != nil {
			return fmt.Errorf("%w: context must be a mapping", ErrInvalid)
		}
	}
	if ctx == nil {
		ctx = map[string]any{}
	}
	if current, ok := ctx["docs_dir"]; ok {
		if current == dir {
			return nil
		}
		if !overrides(opts) {
			return fmt.Errorf("%w: context.docs_dir", ErrHumanOwned)
		}
	}
	ctx["docs_dir"] = dir
	return m.set("context", ctx)
}

func (m *Manifest) guard() error {
	if m.readOnly {
		return ErrUnsupportedVersion
	}
	return nil
}

func overrides(opts []Option) bool {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o.override
}

// write applies the ownership rule to a whole top-level field.
func (m *Manifest) write(key string, value any, opts []Option) error {
	if err := m.guard(); err != nil {
		return err
	}
	if m.doc.Has(key) {
		if m.doc.Same(key, value) {
			return nil
		}
		if !overrides(opts) {
			return fmt.Errorf("%w: %s", ErrHumanOwned, key)
		}
	}
	return m.set(key, value)
}

func (m *Manifest) set(key string, value any) error {
	if err := m.doc.Set(key, value); err != nil {
		return err
	}
	m.modified = true
	return nil
}

// Validate checks the file against schema version 1. It never fails: every
// problem is a diagnostic, and unknown fields are kept and reported as warnings.
func (m *Manifest) Validate() []diagnostic.Diagnostic {
	var out []diagnostic.Diagnostic
	add := func(sev diagnostic.Severity, key, msg string) {
		out = append(out, diagnostic.Diagnostic{Path: m.path, Line: m.doc.Line(key), Severity: sev, Message: msg})
	}
	bad := func(key, msg string) { add(diagnostic.Error, key, msg) }

	m.validateVersion(bad)
	m.validateRequired(bad)
	m.validateOptional(bad)

	for _, key := range m.doc.Keys() {
		if !slices.Contains(known, key) {
			add(diagnostic.Warning, key, fmt.Sprintf("unknown field %q is kept as is", key))
		}
	}
	if _, declared := m.DocsDir(); !declared {
		add(diagnostic.Warning, "context", fmt.Sprintf("context.docs_dir is not set; using %s/", DefaultDocsDir))
	}
	return out
}

func (m *Manifest) validateVersion(bad func(key, msg string)) {
	if !m.doc.Has("schema_version") {
		bad("schema_version", "schema_version is required")
		return
	}
	v, ok := m.schemaVersion()
	switch {
	case !ok:
		bad("schema_version", "schema_version must be an integer")
	case v > SupportedVersion:
		bad("schema_version", fmt.Sprintf("schema_version %d is newer than the supported %d; the file is read-only", v, SupportedVersion))
	case v < 1:
		bad("schema_version", "schema_version must be 1 or more")
	}
}

func (m *Manifest) validateRequired(bad func(key, msg string)) {
	if !m.doc.Has("id") {
		bad("id", "id is required")
	} else if !idPattern.MatchString(m.ID()) {
		bad("id", "id must be kebab-case")
	}
	if !m.doc.Has("kind") {
		bad("kind", "kind is required")
	} else if !slices.Contains(kinds, m.Kind()) {
		bad("kind", "kind must be one of "+strings.Join(kinds, ", "))
	}
	if !m.doc.Has("summary") {
		bad("summary", "summary is required")
	} else if strings.TrimSpace(m.Summary()) == "" {
		bad("summary", "summary must be a non-empty string")
	}
	if !m.doc.Has("stack") {
		bad("stack", "stack is required")
	} else if !m.isStringList("stack") {
		bad("stack", "stack must be a list of strings")
	}
}

func (m *Manifest) validateOptional(bad func(key, msg string)) {
	if m.doc.Has("dependencies") {
		if !m.isStringList("dependencies") {
			bad("dependencies", "dependencies must be a list of ids")
		} else if err := checkDependencies(m.Dependencies()); err != nil {
			bad("dependencies", err.Error())
		}
	}
	if m.doc.Has("criticality") {
		if err := checkLevel(Level(m.text("criticality"))); err != nil {
			bad("criticality", err.Error())
		}
	}
	if m.doc.Has("interfaces") {
		var list []Interface
		if err := m.doc.Decode("interfaces", &list); err != nil {
			bad("interfaces", "interfaces must be a list of name and protocol")
		}
		for _, in := range list {
			if in.Name == "" || in.Protocol == "" {
				bad("interfaces", "every interface needs a name and a protocol")
				break
			}
		}
	}
	if m.doc.Has("context") {
		var ctx map[string]any
		if err := m.doc.Decode("context", &ctx); err != nil {
			bad("context", "context must be a mapping")
		} else if dir, ok := ctx["docs_dir"]; ok {
			if s, isString := dir.(string); !isString {
				bad("context", "context.docs_dir must be a string")
			} else if err := checkDocsDir(s); err != nil {
				bad("context", err.Error())
			}
		}
	}
}

func (m *Manifest) isStringList(key string) bool {
	var v []string
	return m.doc.Decode(key, &v) == nil
}
