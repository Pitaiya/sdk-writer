package manifest

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Pitaiya/sdk-writer/diagnostic"
)

const sample = `# Payments service manifest.
schema_version: 1
id: payments # do not rename
kind: service
summary: Handles payments.

stack:
  - go
interfaces:
  - name: http-api
    protocol: http
dependencies:
  - db
`

func parse(t *testing.T, src string) *Manifest {
	t.Helper()
	m, err := Parse("service.yaml", []byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return m
}

func messages(list []diagnostic.Diagnostic, sev diagnostic.Severity) []string {
	var out []string
	for _, d := range list {
		if d.Severity == sev {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestReadsTheFields(t *testing.T) {
	m := parse(t, sample)

	if m.ID() != "payments" || m.Kind() != "service" || m.Summary() != "Handles payments." {
		t.Fatalf("id/kind/summary = %q %q %q", m.ID(), m.Kind(), m.Summary())
	}
	if !slices.Equal(m.Stack(), []string{"go"}) || !slices.Equal(m.Dependencies(), []string{"db"}) {
		t.Fatalf("stack %v, dependencies %v", m.Stack(), m.Dependencies())
	}
	if got := m.Interfaces(); len(got) != 1 || got[0] != (Interface{Name: "http-api", Protocol: "http"}) {
		t.Fatalf("interfaces = %v", got)
	}
	if _, ok := m.Criticality(); ok {
		t.Fatal("no criticality is declared")
	}
	if dir, declared := m.DocsDir(); dir != "docs" || declared {
		t.Fatalf("DocsDir = %q, %v", dir, declared)
	}
	if m.Path() != "service.yaml" || m.Modified() || m.ReadOnly() {
		t.Fatal("a freshly parsed manifest is unmodified and writable")
	}
}

func TestAnUntouchedManifestIsByteIdentical(t *testing.T) {
	if got := string(parse(t, sample).Bytes()); got != sample {
		t.Fatalf("Bytes changed:\n%s", got)
	}
}

func TestSettersFillInWhatIsMissingAndKeepTheRest(t *testing.T) {
	m := parse(t, sample)

	if err := m.SetCriticality(High); err != nil {
		t.Fatal(err)
	}
	if err := m.SetDocsDir("documentation"); err != nil {
		t.Fatal(err)
	}

	want := sample + "criticality: high\ncontext:\n  docs_dir: documentation\n"
	if got := string(m.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if !m.Modified() {
		t.Fatal("Modified must be true")
	}
	if level, ok := m.Criticality(); !ok || level != High {
		t.Fatalf("Criticality = %q, %v", level, ok)
	}
	if dir, declared := m.DocsDir(); dir != "documentation" || !declared {
		t.Fatalf("DocsDir = %q, %v", dir, declared)
	}
}

func TestRepeatingTheCurrentValueChangesNothing(t *testing.T) {
	m := parse(t, sample)

	for _, err := range []error{
		m.SetSummary("Handles payments."),
		m.SetStack([]string{"go"}),
		m.SetDependencies([]string{"db"}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	if m.Modified() || string(m.Bytes()) != sample {
		t.Fatal("repeating a value must not modify the file")
	}
}

func TestReplacingAUserValueNeedsOverride(t *testing.T) {
	m := parse(t, sample)

	checks := map[string]error{
		"summary":      m.SetSummary("Something else."),
		"stack":        m.SetStack([]string{"ruby"}),
		"dependencies": m.SetDependencies([]string{"cache"}),
	}
	for field, err := range checks {
		if !errors.Is(err, ErrHumanOwned) || !strings.Contains(err.Error(), field) {
			t.Fatalf("%s: %v", field, err)
		}
	}
	if m.Modified() || string(m.Bytes()) != sample {
		t.Fatal("a refused change must leave the file alone")
	}
}

func TestOverrideReplacesAUserValue(t *testing.T) {
	m := parse(t, sample)

	if err := m.SetDependencies([]string{"db", "cache"}, Override()); err != nil {
		t.Fatal(err)
	}

	want := strings.Replace(sample, "dependencies:\n  - db\n", "dependencies:\n  - db\n  - cache\n", 1)
	if got := string(m.Bytes()); got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestCriticalityAndDocsDirAreUserOwnedToo(t *testing.T) {
	m := parse(t, sample+"criticality: low\ncontext:\n  docs_dir: docs\n  other: kept\n")

	if err := m.SetCriticality(Critical); !errors.Is(err, ErrHumanOwned) {
		t.Fatalf("criticality: %v", err)
	}
	if err := m.SetCriticality(Low); err != nil {
		t.Fatalf("repeating criticality: %v", err)
	}
	if err := m.SetDocsDir("other-dir"); !errors.Is(err, ErrHumanOwned) {
		t.Fatalf("docs_dir: %v", err)
	}
	if err := m.SetDocsDir("docs"); err != nil {
		t.Fatalf("repeating docs_dir: %v", err)
	}
	if m.Modified() {
		t.Fatal("nothing should have changed")
	}

	if err := m.SetDocsDir("guides", Override()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.Bytes()), "docs_dir: guides") || !strings.Contains(string(m.Bytes()), "other: kept") {
		t.Fatalf("override must keep the other context keys:\n%s", m.Bytes())
	}
}

func TestASetterRefusesOnlyWhatItsOwnChangeInvalidates(t *testing.T) {
	m := parse(t, strings.Replace(sample, "kind: service", "kind: bogus", 1))

	if err := m.SetCriticality(High); err != nil {
		t.Fatalf("a pre-existing problem elsewhere must not block: %v", err)
	}

	for name, err := range map[string]error{
		"criticality":  m.SetCriticality("urgent", Override()),
		"dependencies": m.SetDependencies([]string{"Bad Id"}, Override()),
		"duplicate":    m.SetDependencies([]string{"db", "db"}, Override()),
		"summary":      m.SetSummary("  ", Override()),
		"docs_dir":     m.SetDocsDir("../outside", Override()),
		"absolute":     m.SetDocsDir("/etc", Override()),
		"dot":          m.SetDocsDir(".", Override()),
		"backslash":    m.SetDocsDir(`a\b`, Override()),
	} {
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestNewerSchemaVersionIsReadOnly(t *testing.T) {
	m := parse(t, strings.Replace(sample, "schema_version: 1", "schema_version: 2", 1))

	if !m.ReadOnly() {
		t.Fatal("a newer schema_version must be read-only")
	}
	if m.ID() != "payments" {
		t.Fatal("a read-only manifest is still readable")
	}
	if err := m.SetCriticality(High); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("SetCriticality: %v", err)
	}
	if err := m.SetDocsDir("x"); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("SetDocsDir: %v", err)
	}
}

func TestValidateAcceptsAGoodManifest(t *testing.T) {
	got := parse(t, sample+"criticality: high\ncontext:\n  docs_dir: docs\n").Validate()

	if len(got) != 0 {
		t.Fatalf("diagnostics = %v", got)
	}
}

func TestValidateWarnsWhenDocsDirIsNotDeclared(t *testing.T) {
	got := parse(t, sample).Validate()

	if len(got) != 1 || got[0].Severity != diagnostic.Warning || !strings.Contains(got[0].Message, "context.docs_dir is not set") {
		t.Fatalf("diagnostics = %v", got)
	}
}

func TestValidateReportsEveryProblemWithItsLine(t *testing.T) {
	src := `schema_version: 1
id: Not Kebab
kind: bogus
stack: nope
dependencies: [Bad]
criticality: urgent
interfaces:
  - name: only-a-name
context:
  docs_dir: ../up
`
	m := parse(t, src)

	errs := messages(m.Validate(), diagnostic.Error)
	for _, want := range []string{
		"id must be kebab-case", "kind must be one of", "summary is required",
		"stack must be a list of strings", "dependency", "criticality", "every interface", "docs_dir",
	} {
		if !slices.ContainsFunc(errs, func(s string) bool { return strings.Contains(s, want) }) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
	for _, d := range m.Validate() {
		if strings.Contains(d.Message, "id must be kebab-case") && d.Line != 2 {
			t.Fatalf("id problem on line %d, want 2", d.Line)
		}
	}
}

func TestValidateReportsMissingRequiredFields(t *testing.T) {
	errs := messages(parse(t, "criticality: low\n").Validate(), diagnostic.Error)

	for _, want := range []string{"schema_version is required", "id is required", "kind is required", "summary is required", "stack is required"} {
		if !slices.Contains(errs, want) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
}

func TestValidateReportsVersionProblems(t *testing.T) {
	for src, want := range map[string]string{
		"schema_version: one\n": "must be an integer",
		"schema_version: 0\n":   "1 or more",
		"schema_version: 9\n":   "newer than the supported",
	} {
		errs := messages(parse(t, src).Validate(), diagnostic.Error)
		if !slices.ContainsFunc(errs, func(s string) bool { return strings.Contains(s, want) }) {
			t.Fatalf("%q: missing %q in %v", src, want, errs)
		}
	}
}

func TestUnknownFieldsAreKeptAndReportedAsWarnings(t *testing.T) {
	m := parse(t, sample+"owner_team: payments\nscanners:\n  debt:\n")

	warns := messages(m.Validate(), diagnostic.Warning)
	if !slices.ContainsFunc(warns, func(s string) bool { return strings.Contains(s, `"owner_team"`) }) {
		t.Fatalf("warnings = %v", warns)
	}
	if slices.ContainsFunc(warns, func(s string) bool { return strings.Contains(s, `"scanners"`) }) {
		t.Fatal("scanners belongs to the parrot and is a known field")
	}
	if err := m.SetCriticality(High); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.Bytes()), "owner_team: payments") {
		t.Fatal("an unknown field must survive a change")
	}
}

func TestParseFailsOnlyOnUnreadableYAML(t *testing.T) {
	for _, src := range []string{"id: [unclosed\n", "- a\n- b\n"} {
		if _, err := Parse("service.yaml", []byte(src)); err == nil || !strings.Contains(err.Error(), "service.yaml") {
			t.Fatalf("%q: %v", src, err)
		}
	}
}

func TestNewWritesTheKeysInAFixedOrder(t *testing.T) {
	m, err := New("service.yaml", Spec{
		ID: "payments", Kind: "service", Summary: "Handles payments.",
		Stack:        []string{"go"},
		Interfaces:   []Interface{{Name: "http-api", Protocol: "http"}},
		Dependencies: []string{"db"},
		Criticality:  High,
		DocsDir:      "docs",
	})
	if err != nil {
		t.Fatal(err)
	}

	want := `schema_version: 1
id: payments
kind: service
summary: Handles payments.
stack:
  - go
interfaces:
  - name: http-api
    protocol: http
dependencies:
  - db
criticality: high
context:
  docs_dir: docs
`
	if got := string(m.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if !m.Modified() {
		t.Fatal("a new manifest counts as modified")
	}
	if diags := m.Validate(); len(diags) != 0 {
		t.Fatalf("a new manifest must be valid: %v", diags)
	}
}

func TestNewOmitsTheOptionalFieldsAndWritesAnEmptyStack(t *testing.T) {
	m, err := New("service.yaml", Spec{ID: "worker-a", Kind: "worker", Summary: "Does work."})
	if err != nil {
		t.Fatal(err)
	}

	want := "schema_version: 1\nid: worker-a\nkind: worker\nsummary: Does work.\nstack: []\n"
	if got := string(m.Bytes()); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestNewIsDeterministic(t *testing.T) {
	spec := Spec{ID: "a", Kind: "app", Summary: "s", Stack: []string{"go"}, Dependencies: []string{"b", "c"}}
	first, _ := New("service.yaml", spec)
	second, _ := New("service.yaml", spec)

	if string(first.Bytes()) != string(second.Bytes()) {
		t.Fatal("the same spec must give the same bytes")
	}
}

func TestNewRejectsAnInvalidSpec(t *testing.T) {
	valid := Spec{ID: "a", Kind: "app", Summary: "s"}
	for name, mutate := range map[string]func(*Spec){
		"id":          func(s *Spec) { s.ID = "A" },
		"kind":        func(s *Spec) { s.Kind = "library" },
		"summary":     func(s *Spec) { s.Summary = "" },
		"dependency":  func(s *Spec) { s.Dependencies = []string{"Bad"} },
		"criticality": func(s *Spec) { s.Criticality = "urgent" },
		"docs_dir":    func(s *Spec) { s.DocsDir = "/abs" },
	} {
		spec := valid
		mutate(&spec)
		if _, err := New("service.yaml", spec); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
