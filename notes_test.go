package sdkwriter_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	sdkwriter "github.com/Pitaiya/sdk-writer"
	"github.com/Pitaiya/sdk-writer/changeset"
	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/internal/golden"
	"github.com/Pitaiya/sdk-writer/manifest"
	"github.com/Pitaiya/sdk-writer/note"
	"github.com/Pitaiya/sdk-writer/owner"
)

var manifestWithInterface = golden.MustRead("testdata/repo/service.yaml")

var overview = golden.MustRead("testdata/repo/docs/overview.md")

func repo(t *testing.T) fstest.MapFS { return golden.Tree(t, "testdata/repo") }

func errorMessages(list []diagnostic.Diagnostic) []string {
	var out []string
	for _, d := range list {
		if d.Severity == diagnostic.Error {
			out = append(out, d.Message)
		}
	}
	return out
}

func contains(list []string, part string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, part) })
}

func TestOpenFindsOnlyTheContextDocuments(t *testing.T) {
	ws, diags := open(t, repo(t))

	notes := ws.Notes()
	if len(notes) != 1 || notes[0].ID() != "payments-overview" || notes[0].Path() != "docs/overview.md" {
		t.Fatalf("Notes = %v", notes)
	}
	if ws.Note("payments-overview") == nil || ws.Note("missing") != nil {
		t.Fatal("Note looks the document up by id")
	}
	if len(diags) != 0 {
		t.Fatalf("diagnostics = %v", diags)
	}
	if plan, _ := ws.Plan(); !plan.Empty() {
		t.Fatalf("opening must plan nothing: %v", plan)
	}
}

func TestDocumentsAreFoundInTheFolderTheManifestNames(t *testing.T) {
	fsys := tree(map[string]string{
		"service.yaml":       strings.Replace(manifestWithInterface, "docs_dir: docs", "docs_dir: guides", 1),
		"docs/overview.md":   overview,
		"guides/overview.md": strings.Replace(overview, "payments-overview", "guide-overview", 1),
	})

	ws, _ := open(t, fsys)

	if notes := ws.Notes(); len(notes) != 1 || notes[0].ID() != "guide-overview" {
		t.Fatalf("Notes = %v", notes)
	}
}

func TestWithoutADocsDirTheDefaultFolderIsUsedAndTheUserIsWarned(t *testing.T) {
	manifestNoDir := strings.Replace(manifestWithInterface, "context:\n  docs_dir: docs\n", "", 1)
	ws, diags := open(t, tree(map[string]string{"service.yaml": manifestNoDir, "docs/overview.md": overview}))

	if len(ws.Notes()) != 1 {
		t.Fatal("the default folder must be searched")
	}
	var warned bool
	for _, d := range diags {
		warned = warned || (d.Severity == diagnostic.Warning && strings.Contains(d.Message, "context.docs_dir is not set"))
	}
	if !warned {
		t.Fatalf("diagnostics = %v", diags)
	}
}

func TestOpenReportsBrokenFrontmatterAsAWarningAndKeepsGoing(t *testing.T) {
	fsys := repo(t)
	fsys["docs/broken.md"] = &fstest.MapFile{Data: []byte("---\nid: [oops\n---\n")}
	fsys["docs/unclosed.md"] = &fstest.MapFile{Data: []byte("---\nid: a\n")}

	ws, diags := open(t, fsys)

	if len(ws.Notes()) != 1 {
		t.Fatal("unreadable files are skipped")
	}
	var warnings int
	for _, d := range diags {
		if d.Severity == diagnostic.Warning && strings.Contains(d.Message, "not read as a context document") {
			warnings++
		}
	}
	if warnings != 2 {
		t.Fatalf("diagnostics = %v", diags)
	}
}

func TestOpenReportsADuplicateDocumentId(t *testing.T) {
	fsys := repo(t)
	fsys["docs/copy.md"] = &fstest.MapFile{Data: []byte(overview)}

	ws, diags := open(t, fsys)

	if !contains(errorMessages(diags), `document id "payments-overview" is already used by docs/copy.md`) {
		t.Fatalf("diagnostics = %v", diags)
	}
	if len(ws.Notes()) != 1 {
		t.Fatal("only the first document with an id is kept")
	}
}

func TestValidateChecksADocumentAgainstTheManifest(t *testing.T) {
	fsys := repo(t)
	fsys["docs/other.md"] = &fstest.MapFile{Data: []byte(strings.NewReplacer("payments-overview", "other", "service: payments", "service: billing").Replace(overview))}
	fsys["docs/api.md"] = &fstest.MapFile{Data: []byte("---\nschema_version: 1\nid: api\ntype: interface\ntitle: API\nservice: payments\ninterface: grpc-api\ndirection: exposes\nspec: api/missing.yaml\n---\n")}

	_, diags := open(t, fsys)

	errs := errorMessages(diags)
	if !contains(errs, `service "billing" does not match the id of service.yaml ("payments")`) || !contains(errs, `declares no interface named "grpc-api"`) {
		t.Fatalf("errors = %v", errs)
	}
	var missingSpec bool
	for _, d := range diags {
		missingSpec = missingSpec || (d.Severity == diagnostic.Warning && strings.Contains(d.Message, "spec file api/missing.yaml does not exist"))
	}
	if !missingSpec {
		t.Fatalf("diagnostics = %v", diags)
	}
}

func TestUpsertNoteCreatesADocumentInTheDocsFolder(t *testing.T) {
	ws, _ := open(t, repo(t))

	doc, err := ws.UpsertNote(note.Spec{
		ID: "payments-http-api", Type: note.InterfaceDoc, Title: "API HTTP", Service: "payments",
		Interface: "http-api", Direction: note.Exposes, SpecPath: "api/openapi.yaml",
	})
	if err != nil {
		t.Fatal(err)
	}

	if doc.Path() != "docs/payments-http-api.md" || ws.Note("payments-http-api") != doc {
		t.Fatalf("path %q", doc.Path())
	}
	plan, err := ws.Plan()
	if err != nil || len(plan.Files) != 1 || plan.Files[0].Op != changeset.Create || plan.Files[0].Path != "docs/payments-http-api.md" {
		t.Fatalf("Plan = %v, %v", plan, err)
	}
	if got := ws.Validate(); len(got) != 0 {
		t.Fatalf("a created document must validate: %v", got)
	}
}

func TestUpsertNoteRefusesWhatWouldBeInvalid(t *testing.T) {
	ws, _ := open(t, repo(t))

	for name, spec := range map[string]note.Spec{
		"other service":     {ID: "a", Type: note.ServiceDoc, Title: "A", Service: "billing"},
		"undeclared iface":  {ID: "b", Type: note.InterfaceDoc, Title: "B", Service: "payments", Interface: "grpc-api", Direction: note.Exposes},
		"bad id":            {ID: "Bad", Type: note.ServiceDoc, Title: "A", Service: "payments"},
		"runbook no alerts": {ID: "c", Type: note.Runbook, Title: "C", Service: "payments"},
	} {
		if _, err := ws.UpsertNote(spec); !errors.Is(err, note.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if len(ws.Notes()) != 1 {
		t.Fatal("a refused document must not be added")
	}
	if plan, _ := ws.Plan(); !plan.Empty() {
		t.Fatalf("a refused document must not be planned: %v", plan)
	}
}

func TestUpsertNoteRefusesToTakeAPathThatIsNotOurs(t *testing.T) {
	fsys := repo(t)
	fsys["docs/taken.md"] = &fstest.MapFile{Data: []byte("# Somebody's docs\n")}
	ws, _ := open(t, fsys)

	_, err := ws.UpsertNote(note.Spec{ID: "taken", Type: note.ServiceDoc, Title: "Taken", Service: "payments"})

	if !errors.Is(err, sdkwriter.ErrPathTaken) {
		t.Fatalf("UpsertNote: %v", err)
	}
}

func TestUpsertNoteOnAnExistingDocumentAppliesTheOwnershipRule(t *testing.T) {
	ws, _ := open(t, repo(t))
	spec := note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Title: "Payments", Service: "payments", Tags: []string{"core"}, Links: map[string][]string{"depends_on": {"db"}, "affects": {"checkout"}}}

	doc, err := ws.UpsertNote(spec)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(doc.Tags(), []string{"core"}) || !slices.Equal(doc.Links()["depends_on"], []string{"db"}) {
		t.Fatalf("tags %v links %v", doc.Tags(), doc.Links())
	}
	plan, _ := ws.Plan()
	if len(plan.Files) != 1 || plan.Files[0].Op != changeset.Update {
		t.Fatalf("Plan = %v", plan)
	}
	body := string(plan.Files[0].Content)
	if !strings.HasSuffix(body, "---\n\n# Payments\n\nWritten by the team.\n") {
		t.Fatalf("the body must not change:\n%s", body)
	}

	spec.Title = "A different title"
	if _, err := ws.UpsertNote(spec); !errors.Is(err, owner.ErrHumanOwned) {
		t.Fatalf("replacing the title: %v", err)
	}
	if ws.Note("payments-overview").Title() != "Payments" {
		t.Fatal("a refused update must leave the document as it was")
	}
	if _, err := ws.UpsertNote(spec, owner.Override()); err != nil || ws.Note("payments-overview").Title() != "A different title" {
		t.Fatalf("Override must replace the title: %v", err)
	}
}

func TestUpsertNoteUpdateIsAllOrNothing(t *testing.T) {
	ws, _ := open(t, repo(t))

	_, err := ws.UpsertNote(note.Spec{
		ID: "payments-overview", Type: note.ServiceDoc, Service: "payments",
		Tags:  []string{"core"},
		Links: map[string][]string{"blocks": {"x"}},
	})

	if !errors.Is(err, note.ErrInvalid) {
		t.Fatalf("UpsertNote: %v", err)
	}
	if ws.Note("payments-overview").Tags() != nil || ws.Note("payments-overview").Modified() {
		t.Fatal("a failed update must not leave half the changes behind")
	}
}

func TestUpsertNoteCannotChangeTheIdentityOfADocument(t *testing.T) {
	ws, _ := open(t, repo(t))
	base := note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Service: "payments"}

	for name, mutate := range map[string]func(*note.Spec){
		"type":      func(s *note.Spec) { s.Type = note.Runbook },
		"service":   func(s *note.Spec) { s.Service = "billing" },
		"interface": func(s *note.Spec) { s.Interface = "http-api" },
		"direction": func(s *note.Spec) { s.Direction = note.Consumes },
	} {
		spec := base
		mutate(&spec)
		if _, err := ws.UpsertNote(spec); !errors.Is(err, note.ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestPlanListsEveryChangedFileSortedByPath(t *testing.T) {
	ws, _ := open(t, repo(t))
	_ = ws.Manifest().SetCriticality(manifest.High)
	_, _ = ws.UpsertNote(note.Spec{ID: "zeta", Type: note.ServiceDoc, Title: "Z", Service: "payments"})
	_, _ = ws.UpsertNote(note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Service: "payments", Tags: []string{"core"}})

	plan, err := ws.Plan()
	if err != nil {
		t.Fatal(err)
	}

	var paths []string
	for _, f := range plan.Files {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"docs/overview.md", "docs/zeta.md", "service.yaml"}) {
		t.Fatalf("paths = %v", paths)
	}
}

func TestPlanningTheSameDocumentsAgainIsEmpty(t *testing.T) {
	fsys := repo(t)
	ws, _ := open(t, fsys)
	spec := note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Service: "payments", Tags: []string{"core"}, Links: map[string][]string{"affects": {"checkout"}}}
	_, _ = ws.UpsertNote(spec)
	plan, _ := ws.Plan()
	fsys["docs/overview.md"] = &fstest.MapFile{Data: plan.Files[0].Content}

	again, _ := open(t, fsys)
	if _, err := again.UpsertNote(spec); err != nil {
		t.Fatal(err)
	}

	if second, _ := again.Plan(); !second.Empty() {
		t.Fatalf("applying the same change again must plan nothing: %v", second)
	}
}

func TestACreatedPlanAppliesToADirectoryAndReopensCleanly(t *testing.T) {
	ws, _ := open(t, tree(nil))
	_ = ws.CreateManifest(manifest.Spec{
		ID: "payments", Kind: "service", Summary: "Handles payments.", Stack: []string{"go"},
		Interfaces: []manifest.Interface{{Name: "http-api", Protocol: "http"}}, DocsDir: "docs",
	})
	_, err := ws.UpsertNote(note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Title: "Payments", Service: "payments"})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := ws.Plan()
	dir := t.TempDir()

	if err := changeset.ApplyDir(dir, plan); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "docs", "payments-overview.md")); err != nil {
		t.Fatal(err)
	}
	reopened, diags, err := sdkwriter.Open(os.DirFS(dir))
	if err != nil || diagnostic.HasErrors(diags) || len(reopened.Notes()) != 1 {
		t.Fatalf("the written tree must open cleanly: %v %v", diags, err)
	}
	if second, _ := reopened.Plan(); !second.Empty() {
		t.Fatal("reopening the written tree must plan nothing")
	}
}

func TestADocumentWorksWithoutAManifest(t *testing.T) {
	ws, _ := open(t, tree(map[string]string{"docs/overview.md": overview}))

	if len(ws.Notes()) != 1 {
		t.Fatal("documents are found even without service.yaml")
	}
	if _, err := ws.UpsertNote(note.Spec{ID: "new-doc", Type: note.ServiceDoc, Title: "New", Service: "anything"}); err != nil {
		t.Fatalf("with no service.yaml there is nothing to cross-check: %v", err)
	}
}

func TestPlanContentMatchesTheGoldenFiles(t *testing.T) {
	ws, _ := open(t, repo(t))
	if err := ws.Manifest().SetCriticality(manifest.High); err != nil {
		t.Fatal(err)
	}
	_, err := ws.UpsertNote(note.Spec{
		ID: "payments-http-api", Type: note.InterfaceDoc, Title: "API HTTP", Service: "payments",
		Interface: "http-api", Direction: note.Exposes, SpecPath: "api/openapi.yaml",
		Owners: []string{"@payments-team"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ws.UpsertNote(note.Spec{
		ID: "payments-overview", Type: note.ServiceDoc, Service: "payments",
		Tags: []string{"core"}, Links: map[string][]string{"depends_on": {"db"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	plan, err := ws.Plan()
	if err != nil {
		t.Fatal(err)
	}

	if len(plan.Files) != 3 {
		t.Fatalf("Plan = %v", plan)
	}
	for _, f := range plan.Files {
		name := strings.ReplaceAll(f.Path, "/", "__") + "." + string(f.Op) + ".golden"
		golden.Assert(t, "testdata/plan/"+name, string(f.Content))
	}
}

func TestUpsertNoteCreatesADocumentWithACustomBody(t *testing.T) {
	ws, _ := open(t, repo(t))

	doc, err := ws.UpsertNote(note.Spec{ID: "custom", Type: note.ServiceDoc, Title: "Custom", Service: "payments", Body: "Text written by the caller."})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(string(doc.Bytes()), "---"+"\n\nText written by the caller.\n") {
		t.Fatalf("content = %q", doc.Bytes())
	}
}

func TestUpsertNoteNeverChangesTheTextOfAnExistingDocument(t *testing.T) {
	ws, _ := open(t, repo(t))

	_, err := ws.UpsertNote(note.Spec{ID: "payments-overview", Type: note.ServiceDoc, Service: "payments", Body: "Replacement text."})

	if !errors.Is(err, note.ErrInvalid) || !strings.Contains(err.Error(), "belongs to people") {
		t.Fatalf("UpsertNote: %v", err)
	}
	if plan, _ := ws.Plan(); !plan.Empty() {
		t.Fatal("a refused update must plan nothing")
	}
}
