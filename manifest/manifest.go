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
	"github.com/Pitaiya/sdk-writer/internal/field"
	"github.com/Pitaiya/sdk-writer/internal/yamlx"
	"github.com/Pitaiya/sdk-writer/owner"
)

// SupportedVersion is the newest schema_version this library writes.
const SupportedVersion = 1

// DefaultDocsDir is where documents live when service.yaml does not say.
const DefaultDocsDir = "docs"

var (
	// ErrHumanOwned is returned when a change would replace a value the user
	// declared. Pass Override when the user asked for the change.
	ErrHumanOwned = owner.ErrHumanOwned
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

// AIMode is an operation mode of the ai block.
type AIMode string

const (
	AIOff      AIMode = "off"
	AIDiagnose AIMode = "diagnose"
	AIAutofix  AIMode = "autofix"
)

// Interface is an entry of `interfaces`.
type Interface struct {
	Name     string `yaml:"name"`
	Protocol string `yaml:"protocol"`
}

// AI is the ai block of service.yaml. Mode defaults to diagnose when omitted.
type AI struct {
	Mode            AIMode   `yaml:"mode,omitempty"`
	MinCriticality  Level    `yaml:"min_criticality,omitempty"`
	CooldownMinutes *int     `yaml:"cooldown_minutes,omitempty"`
	MaxOpenPRs      *int     `yaml:"max_open_prs,omitempty"`
	AllowedAlerts   []string `yaml:"allowed_alerts,omitempty"`
	ExcludedPaths   []string `yaml:"excluded_paths,omitempty"`
}

// Spec describes a new service.yaml. DocsDir, Criticality and AI are optional.
type Spec struct {
	ID           string
	Kind         string
	Stack        []string
	Interfaces   []Interface
	Dependencies []string
	Criticality  Level
	DocsDir      string
	AI           *AI
}

var (
	idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	kinds     = []string{"service", "worker", "app", "contracts"}
	levels    = []Level{Low, Medium, High, Critical}
	modes     = []AIMode{AIOff, AIDiagnose, AIAutofix}
	// scanners belongs to the parrot, which reads it from this file.
	known = []string{field.SchemaVersion, field.ID, field.Kind, field.Stack, field.Interfaces, field.Dependencies, field.Criticality, field.Context, field.AI, field.Scanners}
)

// Option adjusts a setter.
type Option = owner.Option

// Override lets a setter replace a value the user declared. Use it only for a
// change the user asked for.
func Override() Option { return owner.Override() }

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
	var aiValue map[string]any
	if spec.AI != nil {
		aiValue = aiMap(*spec.AI)
	}
	fields := []struct {
		key   string
		value any
		skip  bool
	}{
		{field.SchemaVersion, SupportedVersion, false},
		{field.ID, spec.ID, false},
		{field.Kind, spec.Kind, false},
		{field.Stack, stack, false},
		{field.Interfaces, spec.Interfaces, len(spec.Interfaces) == 0},
		{field.Dependencies, spec.Dependencies, len(spec.Dependencies) == 0},
		{field.Criticality, string(spec.Criticality), spec.Criticality == ""},
		{field.Context, map[string]any{field.DocsDir: spec.DocsDir}, spec.DocsDir == ""},
		{field.AI, aiValue, spec.AI == nil},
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
		if err := checkDocsDir(s.DocsDir); err != nil {
			return err
		}
	}
	if s.AI != nil {
		return checkAI(*s.AI)
	}
	return nil
}

func checkAI(ai AI) error {
	if ai.Mode != "" && !slices.Contains(modes, ai.Mode) {
		return fmt.Errorf("%w: ai.mode %q must be one of off, diagnose, autofix", ErrInvalid, ai.Mode)
	}
	if ai.MinCriticality != "" && !slices.Contains(levels, ai.MinCriticality) {
		return fmt.Errorf("%w: ai.min_criticality %q must be one of low, medium, high, critical", ErrInvalid, ai.MinCriticality)
	}
	if ai.CooldownMinutes != nil && *ai.CooldownMinutes < 0 {
		return fmt.Errorf("%w: ai.cooldown_minutes must be 0 or more", ErrInvalid)
	}
	if ai.MaxOpenPRs != nil && *ai.MaxOpenPRs < 0 {
		return fmt.Errorf("%w: ai.max_open_prs must be 0 or more", ErrInvalid)
	}
	if err := checkAIList(ai.AllowedAlerts, field.AllowedAlerts, true); err != nil {
		return err
	}
	return checkAIList(ai.ExcludedPaths, field.ExcludedPaths, false)
}

func checkAIList(values []string, name string, unique bool) error {
	seen := map[string]bool{}
	for _, v := range values {
		if v == "" {
			return fmt.Errorf("%w: ai.%s entries must not be empty", ErrInvalid, name)
		}
		if unique && seen[v] {
			return fmt.Errorf("%w: ai.%s entry %q is listed twice", ErrInvalid, name, v)
		}
		seen[v] = true
	}
	return nil
}

func aiMap(ai AI) map[string]any {
	out := map[string]any{}
	if ai.Mode != "" {
		out[field.Mode] = string(ai.Mode)
	}
	if ai.MinCriticality != "" {
		out[field.MinCriticality] = string(ai.MinCriticality)
	}
	if ai.CooldownMinutes != nil {
		out[field.CooldownMinutes] = *ai.CooldownMinutes
	}
	if ai.MaxOpenPRs != nil {
		out[field.MaxOpenPRs] = *ai.MaxOpenPRs
	}
	if len(ai.AllowedAlerts) > 0 {
		out[field.AllowedAlerts] = ai.AllowedAlerts
	}
	if len(ai.ExcludedPaths) > 0 {
		out[field.ExcludedPaths] = ai.ExcludedPaths
	}
	return out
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
	if !m.doc.Has(field.SchemaVersion) || m.doc.Decode(field.SchemaVersion, &v) != nil {
		return 0, false
	}
	return v, true
}

// ID is the service id.
func (m *Manifest) ID() string { return m.text(field.ID) }

// Kind is service, worker, app or contracts.
func (m *Manifest) Kind() string { return m.text(field.Kind) }

// Stack lists the main languages and frameworks.
func (m *Manifest) Stack() []string { return m.list(field.Stack) }

// Dependencies lists the ids of the direct dependencies.
func (m *Manifest) Dependencies() []string { return m.list(field.Dependencies) }

// Interfaces lists the declared interfaces.
func (m *Manifest) Interfaces() []Interface {
	var v []Interface
	if m.doc.Has(field.Interfaces) {
		_ = m.doc.Decode(field.Interfaces, &v)
	}
	return v
}

// Criticality is the declared level, and false when none is declared.
func (m *Manifest) Criticality() (Level, bool) {
	v := m.text(field.Criticality)
	return Level(v), v != ""
}

// DocsDir is where the context documents live and whether the file declares
// it. Without a declaration it is DefaultDocsDir.
func (m *Manifest) DocsDir() (string, bool) {
	var ctx map[string]any
	if m.doc.Has(field.Context) {
		_ = m.doc.Decode(field.Context, &ctx)
	}
	if dir, ok := ctx[field.DocsDir].(string); ok && dir != "" {
		return dir, true
	}
	return DefaultDocsDir, false
}

// SetStack writes the stack.
func (m *Manifest) SetStack(stack []string, opts ...Option) error {
	if stack == nil {
		stack = []string{}
	}
	return m.write(field.Stack, stack, opts)
}

// SetDependencies writes the dependencies, keeping the given order.
func (m *Manifest) SetDependencies(ids []string, opts ...Option) error {
	if err := checkDependencies(ids); err != nil {
		return err
	}
	if ids == nil {
		ids = []string{}
	}
	return m.write(field.Dependencies, ids, opts)
}

// AI is the declared ai block, and false when the file does not declare it.
func (m *Manifest) AI() (AI, bool) {
	var ai AI
	if !m.doc.Has(field.AI) {
		return AI{}, false
	}
	_ = m.doc.Decode(field.AI, &ai)
	return ai, true
}

// SetAI writes the ai block. Filling in an absent block or repeating its current
// value needs no Override; replacing a different value does.
func (m *Manifest) SetAI(ai AI, opts ...Option) error {
	if err := checkAI(ai); err != nil {
		return err
	}
	return m.write(field.AI, aiMap(ai), opts)
}

// SetCriticality writes the declared criticality.
func (m *Manifest) SetCriticality(level Level, opts ...Option) error {
	if err := checkLevel(level); err != nil {
		return err
	}
	return m.write(field.Criticality, string(level), opts)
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
	if m.doc.Has(field.Context) {
		if err := m.doc.Decode(field.Context, &ctx); err != nil {
			return fmt.Errorf("%w: context must be a mapping", ErrInvalid)
		}
	}
	if ctx == nil {
		ctx = map[string]any{}
	}
	if current, ok := ctx[field.DocsDir]; ok {
		if current == dir {
			return nil
		}
		if !owner.Overrides(opts) {
			return owner.Refuse("context.docs_dir")
		}
	}
	ctx[field.DocsDir] = dir
	return m.set(field.Context, ctx)
}

func (m *Manifest) guard() error {
	if m.readOnly {
		return ErrUnsupportedVersion
	}
	return nil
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
		if !owner.Overrides(opts) {
			return owner.Refuse(key)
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
		add(diagnostic.Warning, field.Context, fmt.Sprintf("context.docs_dir is not set; using %s/", DefaultDocsDir))
	}
	return out
}

func (m *Manifest) validateVersion(bad func(key, msg string)) {
	if !m.doc.Has(field.SchemaVersion) {
		bad(field.SchemaVersion, "schema_version is required")
		return
	}
	v, ok := m.schemaVersion()
	switch {
	case !ok:
		bad(field.SchemaVersion, "schema_version must be an integer")
	case v > SupportedVersion:
		bad(field.SchemaVersion, fmt.Sprintf("schema_version %d is newer than the supported %d; the file is read-only", v, SupportedVersion))
	case v < 1:
		bad(field.SchemaVersion, "schema_version must be 1 or more")
	}
}

func (m *Manifest) validateRequired(bad func(key, msg string)) {
	if !m.doc.Has(field.ID) {
		bad(field.ID, "id is required")
	} else if !idPattern.MatchString(m.ID()) {
		bad(field.ID, "id must be kebab-case")
	}
	if !m.doc.Has(field.Kind) {
		bad(field.Kind, "kind is required")
	} else if !slices.Contains(kinds, m.Kind()) {
		bad(field.Kind, "kind must be one of "+strings.Join(kinds, ", "))
	}
	if !m.doc.Has(field.Stack) {
		bad(field.Stack, "stack is required")
	} else if !m.isStringList(field.Stack) {
		bad(field.Stack, "stack must be a list of strings")
	}
}

func (m *Manifest) validateOptional(bad func(key, msg string)) {
	if m.doc.Has(field.Dependencies) {
		if !m.isStringList(field.Dependencies) {
			bad(field.Dependencies, "dependencies must be a list of ids")
		} else if err := checkDependencies(m.Dependencies()); err != nil {
			bad(field.Dependencies, err.Error())
		}
	}
	if m.doc.Has(field.Criticality) {
		if err := checkLevel(Level(m.text(field.Criticality))); err != nil {
			bad(field.Criticality, err.Error())
		}
	}
	if m.doc.Has(field.AI) {
		var raw map[string]any
		if err := m.doc.Decode(field.AI, &raw); err != nil || raw == nil {
			bad(field.AI, "ai must be a mapping")
		} else {
			var ai AI
			if err := m.doc.Decode(field.AI, &ai); err != nil {
				bad(field.AI, "ai fields have invalid types")
			} else if err := checkAI(ai); err != nil {
				bad(field.AI, err.Error())
			}
		}
	}
	if m.doc.Has(field.Interfaces) {
		var list []Interface
		if err := m.doc.Decode(field.Interfaces, &list); err != nil {
			bad(field.Interfaces, "interfaces must be a list of name and protocol")
		}
		for _, in := range list {
			if in.Name == "" || in.Protocol == "" {
				bad(field.Interfaces, "every interface needs a name and a protocol")
				break
			}
		}
	}
	if m.doc.Has(field.Context) {
		var ctx map[string]any
		if err := m.doc.Decode(field.Context, &ctx); err != nil {
			bad(field.Context, "context must be a mapping")
		} else if dir, ok := ctx[field.DocsDir]; ok {
			if s, isString := dir.(string); !isString {
				bad(field.Context, "context.docs_dir must be a string")
			} else if err := checkDocsDir(s); err != nil {
				bad(field.Context, err.Error())
			}
		}
	}
}

func (m *Manifest) isStringList(key string) bool {
	var v []string
	return m.doc.Decode(key, &v) == nil
}
