package note

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/owner"
)

const runbook = `---
# Maintained by the payments team.
schema_version: 1
id: high-error-rate-runbook
type: runbook
title: High error rate
service: payments
alerts: [high-error-rate]

owners:
  - "@payments-team"
---

# High error rate

Check the dashboard first.

<!-- a comment in the body -->
`

func parse(t *testing.T, src string) *Document {
	t.Helper()
	d, err := Parse("docs/runbook.md", []byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return d
}

func errorsOf(list []diagnostic.Diagnostic) []string {
	var out []string
	for _, d := range list {
		if d.Severity == diagnostic.Error {
			out = append(out, d.Message)
		}
	}
	return out
}

func has(list []string, part string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, part) })
}

func TestUntouchedDocumentIsByteIdentical(t *testing.T) {
	if got := string(parse(t, runbook).Bytes()); got != runbook {
		t.Fatalf("Bytes changed:\n%s", got)
	}
}

func TestReadsTheFields(t *testing.T) {
	d := parse(t, runbook)

	if d.ID() != "high-error-rate-runbook" || d.Type() != Runbook || d.Title() != "High error rate" || d.Service() != "payments" {
		t.Fatalf("common fields: %q %q %q %q", d.ID(), d.Type(), d.Title(), d.Service())
	}
	if !slices.Equal(d.Alerts(), []string{"high-error-rate"}) || !slices.Equal(d.Owners(), []string{"@payments-team"}) {
		t.Fatalf("alerts %v, owners %v", d.Alerts(), d.Owners())
	}
	if d.Status() != Active {
		t.Fatalf("Status defaults to active, got %q", d.Status())
	}
	if !d.IsContext() || d.Path() != "docs/runbook.md" || d.Modified() || d.ReadOnly() {
		t.Fatal("a parsed context document is unmodified and writable")
	}
	if d.Tags() != nil || d.Links() != nil || d.InterfaceName() != "" || d.Direction() != "" || d.Spec() != "" {
		t.Fatal("absent fields read as empty")
	}
}

func TestParseTellsPlainDocumentationFromBrokenFrontmatter(t *testing.T) {
	if _, err := Parse("a.md", []byte("# Just docs\n")); !errors.Is(err, ErrNoFrontmatter) {
		t.Fatalf("plain markdown: %v", err)
	}
	if _, err := Parse("a.md", []byte("")); !errors.Is(err, ErrNoFrontmatter) {
		t.Fatalf("empty file: %v", err)
	}
	if _, err := Parse("a.md", []byte("---\nid: a\n# never closed\n")); !errors.Is(err, ErrUnclosed) {
		t.Fatalf("unclosed: %v", err)
	}
	if _, err := Parse("a.md", []byte("---\nid: [oops\n---\n")); err == nil || !strings.Contains(err.Error(), "a.md") {
		t.Fatalf("bad YAML: %v", err)
	}
}

func TestAMarkdownFileWithoutIdAndTypeIsNotOurs(t *testing.T) {
	d := parse(t, "---\ntitle: Notes\n---\nbody\n")

	if d.IsContext() {
		t.Fatal("a file needs both id and type to be a context document")
	}
}

func TestEditingTheFrontmatterNeverTouchesTheBody(t *testing.T) {
	d := parse(t, runbook)

	if err := d.SetStatus(Draft); err != nil {
		t.Fatal(err)
	}
	if err := d.SetTags([]string{"payments"}); err != nil {
		t.Fatal(err)
	}

	got := string(d.Bytes())
	body := runbook[strings.LastIndex(runbook, "---\n")+4:]
	if !strings.HasSuffix(got, "---\n"+body) {
		t.Fatalf("the body changed:\n%s", got)
	}
	if !strings.Contains(got, "# Maintained by the payments team.\n") || !strings.Contains(got, "alerts: [high-error-rate]\n\nowners:") {
		t.Fatalf("comments and blank lines outside the edited keys must stay:\n%s", got)
	}
	if !d.Modified() || d.Status() != Draft || !slices.Equal(d.Tags(), []string{"payments"}) {
		t.Fatal("the new values must be readable")
	}
}

func TestEditsKeepCRLFLineEndings(t *testing.T) {
	d := parse(t, strings.ReplaceAll(runbook, "\n", "\r\n"))

	if err := d.SetStatus(Deprecated); err != nil {
		t.Fatal(err)
	}

	if strings.Contains(strings.ReplaceAll(string(d.Bytes()), "\r\n", ""), "\n") {
		t.Fatal("mixed line endings")
	}
}

func TestSettersFillInWhatIsMissing(t *testing.T) {
	d := parse(t, runbook)

	for _, err := range []error{d.SetStatus(Active), d.SetTags([]string{"a", "b"})} {
		if err != nil {
			t.Fatal(err)
		}
	}

	if d.Status() != Active || len(d.Tags()) != 2 {
		t.Fatal("missing fields must be filled in")
	}
}

func TestRepeatingTheCurrentValueChangesNothing(t *testing.T) {
	d := parse(t, runbook)

	for _, err := range []error{d.SetTitle("High error rate"), d.SetOwners([]string{"@payments-team"}), d.SetAlerts([]string{"high-error-rate"})} {
		if err != nil {
			t.Fatal(err)
		}
	}

	if d.Modified() || string(d.Bytes()) != runbook {
		t.Fatal("repeating a value must not modify the document")
	}
}

func TestReplacingAUserValueNeedsOverride(t *testing.T) {
	d := parse(t, runbook)

	for field, err := range map[string]error{
		"title":  d.SetTitle("Another title"),
		"owners": d.SetOwners([]string{"someone"}),
		"alerts": d.SetAlerts([]string{"other-alert"}),
	} {
		if !errors.Is(err, owner.ErrHumanOwned) || !strings.Contains(err.Error(), field) {
			t.Fatalf("%s: %v", field, err)
		}
	}
	if d.Modified() {
		t.Fatal("a refused change must leave the document alone")
	}

	if err := d.SetOwners([]string{"someone"}, owner.Override()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.Owners(), []string{"someone"}) {
		t.Fatal("Override must replace the value")
	}
}

func TestAddLinkOnlyGrowsAndNeedsNoOverride(t *testing.T) {
	d := parse(t, runbook)

	for _, add := range [][2]string{{"affects", "checkout"}, {"affects", "payments:refund-runbook"}, {"depends_on", "db"}, {"affects", "checkout"}} {
		if err := d.AddLink(add[0], add[1]); err != nil {
			t.Fatal(err)
		}
	}

	links := d.Links()
	if !slices.Equal(links["affects"], []string{"checkout", "payments:refund-runbook"}) || !slices.Equal(links["depends_on"], []string{"db"}) {
		t.Fatalf("links = %v", links)
	}
	again := string(d.Bytes())
	if err := d.AddLink("depends_on", "db"); err != nil || string(d.Bytes()) != again {
		t.Fatal("adding an existing link must change nothing")
	}
}

func TestSettersRefuseOnlyWhatTheirOwnChangeInvalidates(t *testing.T) {
	d := parse(t, strings.Replace(runbook, "type: runbook", "type: bogus", 1))

	if err := d.SetStatus(Draft); err != nil {
		t.Fatalf("a problem elsewhere must not block: %v", err)
	}
	for name, err := range map[string]error{
		"status":      d.SetStatus("done", owner.Override()),
		"title":       d.SetTitle("  ", owner.Override()),
		"multi-line":  d.SetTitle("a\nb", owner.Override()),
		"alerts":      d.SetAlerts(nil, owner.Override()),
		"blank alert": d.SetAlerts([]string{""}, owner.Override()),
		"spec":        d.SetSpec("../x", owner.Override()),
		"relation":    d.AddLink("blocks", "x"),
		"target":      d.AddLink("affects", "Bad Target"),
	} {
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestAddLinkRefusesAMalformedLinksField(t *testing.T) {
	d := parse(t, strings.Replace(runbook, "owners:", "links: not-a-mapping\nowners:", 1))

	if err := d.AddLink("affects", "x"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("AddLink: %v", err)
	}
}

func TestNewerSchemaVersionIsReadOnly(t *testing.T) {
	d := parse(t, strings.Replace(runbook, "schema_version: 1", "schema_version: 2", 1))

	if !d.ReadOnly() {
		t.Fatal("a newer schema_version must be read-only")
	}
	if err := d.SetStatus(Draft); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("SetStatus: %v", err)
	}
	if err := d.AddLink("affects", "x"); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("AddLink: %v", err)
	}
}

func TestValidateAcceptsAGoodDocument(t *testing.T) {
	if got := parse(t, runbook).Validate(); len(got) != 0 {
		t.Fatalf("diagnostics = %v", got)
	}
}

func TestValidateReportsCommonProblemsWithTheirLine(t *testing.T) {
	d := parse(t, `---
schema_version: 1
id: Bad Id
type: runbook
title: ""
service: Bad
tags: oops
status: done
links:
  blocks: [x]
alerts: [a]
---
`)

	list := d.Validate()
	errs := errorsOf(list)
	for _, want := range []string{"id must be kebab-case", "title is required", "service is required", "tags must be a list", "status must be", "relation"} {
		if !has(errs, want) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
	for _, diag := range list {
		if strings.Contains(diag.Message, "id must be kebab-case") && diag.Line != 3 {
			t.Fatalf("id problem on line %d, want 3", diag.Line)
		}
	}
}

func TestValidateReportsMissingRequiredFields(t *testing.T) {
	errs := errorsOf(parse(t, "---\nid: a\ntype: service\n---\n").Validate())

	for _, want := range []string{"schema_version is required", "title is required", "service is required"} {
		if !has(errs, want) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
}

func TestValidateReportsVersionProblems(t *testing.T) {
	for src, want := range map[string]string{
		"---\nschema_version: x\nid: a\ntype: service\n---\n": "must be an integer",
		"---\nschema_version: 0\nid: a\ntype: service\n---\n": "1 or more",
		"---\nschema_version: 5\nid: a\ntype: service\n---\n": "newer than the supported",
	} {
		if errs := errorsOf(parse(t, src).Validate()); !has(errs, want) {
			t.Fatalf("missing %q in %v", want, errs)
		}
	}
}

func TestValidateChecksTheTypeSpecificFields(t *testing.T) {
	cases := map[string]struct{ src, want string }{
		"runbook without alerts":  {"type: runbook\n", "needs alerts"},
		"runbook with empty list": {"type: runbook\nalerts: []\n", "needs alerts"},
		"interface bare":          {"type: interface\n", "needs interface"},
		"interface bad direction": {"type: interface\ninterface: http-api\ndirection: sideways\n", "direction must be"},
		"interface bad spec":      {"type: interface\ninterface: http-api\ndirection: exposes\nspec: ../up\n", "spec"},
	}
	for name, c := range cases {
		src := "---\nschema_version: 1\nid: a\ntitle: T\nservice: payments\n" + c.src + "---\n"
		if errs := errorsOf(parse(t, src).Validate()); !has(errs, c.want) {
			t.Fatalf("%s: missing %q in %v", name, c.want, errs)
		}
	}
}

func TestUnknownFieldsAreKeptAndReportedAsWarnings(t *testing.T) {
	d := parse(t, strings.Replace(runbook, "service: payments", "service: payments\ntag: [typo]\ndirection: exposes", 1))

	var warns []string
	for _, diag := range d.Validate() {
		if diag.Severity == diagnostic.Warning {
			warns = append(warns, diag.Message)
		}
	}
	if !has(warns, `"tag"`) || !has(warns, `"direction"`) {
		t.Fatalf("warnings = %v (direction belongs to interface documents, not runbooks)", warns)
	}
	if err := d.SetStatus(Draft); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(d.Bytes()), "tag: [typo]") {
		t.Fatal("an unknown field must survive a change")
	}
}

func TestNewWritesEachTypeInAFixedOrder(t *testing.T) {
	cases := map[string]struct {
		spec Spec
		want string
	}{
		"service": {
			Spec{ID: "payments-overview", Type: ServiceDoc, Title: "Payments", Service: "payments", Tags: []string{"core"}, Owners: []string{"@team"}, Links: map[string][]string{"depends_on": {"db"}}},
			"---\nschema_version: 1\nid: payments-overview\ntype: service\ntitle: Payments\nservice: payments\ntags:\n  - core\nowners:\n  - '@team'\nlinks:\n  depends_on:\n    - db\n---\n\n# Payments\n",
		},
		"runbook": {
			Spec{ID: "rb", Type: Runbook, Title: "Runbook", Service: "payments", Alerts: []string{"high-error-rate"}, Status: Draft},
			"---\nschema_version: 1\nid: rb\ntype: runbook\ntitle: Runbook\nservice: payments\nalerts:\n  - high-error-rate\nstatus: draft\n---\n\n# Runbook\n",
		},
		"interface": {
			Spec{ID: "api", Type: InterfaceDoc, Title: "API", Service: "payments", Interface: "http-api", Direction: Exposes, SpecPath: "api/openapi.yaml"},
			"---\nschema_version: 1\nid: api\ntype: interface\ntitle: API\nservice: payments\ninterface: http-api\ndirection: exposes\nspec: api/openapi.yaml\n---\n\n# API\n",
		},
	}
	for name, c := range cases {
		d, err := New("docs/"+c.spec.ID+".md", c.spec)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := string(d.Bytes()); got != c.want {
			t.Fatalf("%s:\ngot:\n%q\nwant:\n%q", name, got, c.want)
		}
		if !d.Modified() {
			t.Fatalf("%s: a new document counts as modified", name)
		}
		if diags := d.Validate(); len(diags) != 0 {
			t.Fatalf("%s: a new document must be valid: %v", name, diags)
		}
	}
}

func TestNewIsDeterministic(t *testing.T) {
	spec := Spec{ID: "a", Type: ServiceDoc, Title: "A", Service: "s", Links: map[string][]string{"affects": {"x"}, "depends_on": {"y"}, "documents": {"z"}}}
	first, _ := New("a.md", spec)
	second, _ := New("a.md", spec)

	if string(first.Bytes()) != string(second.Bytes()) {
		t.Fatal("the same spec must give the same bytes")
	}
}

func TestNewRejectsAnInvalidSpec(t *testing.T) {
	valid := Spec{ID: "a", Type: ServiceDoc, Title: "A", Service: "s"}
	for name, mutate := range map[string]func(*Spec){
		"id":               func(s *Spec) { s.ID = "A" },
		"type":             func(s *Spec) { s.Type = "adr" },
		"title":            func(s *Spec) { s.Title = " " },
		"multi-line title": func(s *Spec) { s.Title = "a\nb" },
		"service":          func(s *Spec) { s.Service = "" },
		"status":           func(s *Spec) { s.Status = "done" },
		"link relation":    func(s *Spec) { s.Links = map[string][]string{"blocks": {"x"}} },
		"link target":      func(s *Spec) { s.Links = map[string][]string{"affects": {"Bad Target"}} },
		"runbook alerts":   func(s *Spec) { s.Type = Runbook },
		"interface fields": func(s *Spec) { s.Type = InterfaceDoc },
		"interface spec":   func(s *Spec) { s.Type, s.Interface, s.Direction, s.SpecPath = InterfaceDoc, "i", Exposes, "/abs" },
	} {
		spec := valid
		mutate(&spec)
		if _, err := New("a.md", spec); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
