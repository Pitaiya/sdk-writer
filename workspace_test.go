package sdkwriter_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	sdkwriter "github.com/Pitaiya/sdk-writer"
	"github.com/Pitaiya/sdk-writer/changeset"
	"github.com/Pitaiya/sdk-writer/diagnostic"
	"github.com/Pitaiya/sdk-writer/manifest"
)

const sample = `# Payments service manifest.
schema_version: 1
id: payments
kind: service
summary: Handles payments.
stack:
  - go
context:
  docs_dir: docs
`

func tree(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

func open(t *testing.T, fsys fstest.MapFS) (*sdkwriter.Workspace, []diagnostic.Diagnostic) {
	t.Helper()
	ws, diags, err := sdkwriter.Open(fsys)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return ws, diags
}

func TestOpenAndPlanWithoutChangesGivesAnEmptyChangeSet(t *testing.T) {
	ws, diags := open(t, tree(map[string]string{"service.yaml": sample}))

	if len(diags) != 0 {
		t.Fatalf("diagnostics = %v", diags)
	}
	plan, err := ws.Plan()
	if err != nil || !plan.Empty() {
		t.Fatalf("Plan = %v, %v", plan, err)
	}
}

func TestPlanReturnsAnUpdateWithTheNewContent(t *testing.T) {
	ws, _ := open(t, tree(map[string]string{"service.yaml": sample}))

	if err := ws.Manifest().SetCriticality(manifest.High); err != nil {
		t.Fatal(err)
	}

	plan, err := ws.Plan()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("Plan = %v", plan)
	}
	got := plan.Files[0]
	if got.Path != "service.yaml" || got.Op != changeset.Update || string(got.Content) != sample+"criticality: high\n" {
		t.Fatalf("change = %+v / %q", got, got.Content)
	}
}

func TestPlanIsIdempotent(t *testing.T) {
	ws, _ := open(t, tree(map[string]string{"service.yaml": sample}))
	_ = ws.Manifest().SetCriticality(manifest.High)

	first, _ := ws.Plan()
	second, _ := ws.Plan()

	if len(first.Files) != 1 || string(first.Files[0].Content) != string(second.Files[0].Content) {
		t.Fatal("Plan must not change its answer when called again")
	}
}

func TestPlanningTheSameStateAgainIsEmpty(t *testing.T) {
	fsys := tree(map[string]string{"service.yaml": sample})
	ws, _ := open(t, fsys)
	_ = ws.Manifest().SetCriticality(manifest.High)
	plan, _ := ws.Plan()

	fsys["service.yaml"] = &fstest.MapFile{Data: plan.Files[0].Content}
	again, _ := open(t, fsys)
	if err := again.Manifest().SetCriticality(manifest.High); err != nil {
		t.Fatal(err)
	}

	second, _ := again.Plan()
	if !second.Empty() {
		t.Fatalf("applying the same change again must plan nothing: %v", second)
	}
}

func TestOpenWithoutAManifestAllowsCreatingOne(t *testing.T) {
	ws, diags := open(t, tree(nil))
	if ws.Manifest() != nil || len(diags) != 0 {
		t.Fatalf("Manifest = %v, diags = %v", ws.Manifest(), diags)
	}
	if got := ws.Validate(); len(got) != 0 {
		t.Fatalf("Validate = %v", got)
	}
	if plan, _ := ws.Plan(); !plan.Empty() {
		t.Fatal("nothing to plan before creating")
	}

	err := ws.CreateManifest(manifest.Spec{ID: "payments", Kind: "service", Summary: "Handles payments.", Stack: []string{"go"}})
	if err != nil {
		t.Fatal(err)
	}

	plan, err := ws.Plan()
	if err != nil || len(plan.Files) != 1 || plan.Files[0].Op != changeset.Create || plan.Files[0].Path != "service.yaml" {
		t.Fatalf("Plan = %v, %v", plan, err)
	}
	if !strings.HasPrefix(string(plan.Files[0].Content), "schema_version: 1\nid: payments\n") {
		t.Fatalf("content = %q", plan.Files[0].Content)
	}
}

func TestCreateManifestRefusesToReplaceAnExistingOne(t *testing.T) {
	ws, _ := open(t, tree(map[string]string{"service.yaml": sample}))

	err := ws.CreateManifest(manifest.Spec{ID: "x", Kind: "app", Summary: "s"})

	if !errors.Is(err, sdkwriter.ErrManifestExists) {
		t.Fatalf("CreateManifest: %v", err)
	}
}

func TestCreateManifestRejectsAnInvalidSpec(t *testing.T) {
	ws, _ := open(t, tree(nil))

	if err := ws.CreateManifest(manifest.Spec{ID: "BAD", Kind: "app", Summary: "s"}); !errors.Is(err, manifest.ErrInvalid) {
		t.Fatalf("CreateManifest: %v", err)
	}
	if ws.Manifest() != nil {
		t.Fatal("a rejected spec must not leave a manifest behind")
	}
}

func TestOpenReportsProblemsAsDiagnosticsAndStillOpens(t *testing.T) {
	ws, diags := open(t, tree(map[string]string{"service.yaml": "id: Bad\n"}))

	if !diagnostic.HasErrors(diags) || ws.Manifest() == nil {
		t.Fatalf("diags = %v", diags)
	}
}

func TestOpenFailsWhenTheManifestIsNotYAML(t *testing.T) {
	_, _, err := sdkwriter.Open(tree(map[string]string{"service.yaml": "- not\n- a mapping\n"}))

	if err == nil || !strings.Contains(err.Error(), "service.yaml") {
		t.Fatalf("Open: %v", err)
	}
}

func TestPlanRefusesAChangeThatCannotBeApplied(t *testing.T) {
	ws, _ := open(t, tree(map[string]string{"service.yaml": "schema_version: 2\nid: a\nkind: app\nsummary: s\nstack: []\n"}))

	if err := ws.Manifest().SetCriticality(manifest.High); !errors.Is(err, manifest.ErrUnsupportedVersion) {
		t.Fatalf("SetCriticality: %v", err)
	}
	if plan, _ := ws.Plan(); !plan.Empty() {
		t.Fatal("a refused change must not reach the plan")
	}
}

func TestACreatedPlanAppliesToADirectory(t *testing.T) {
	ws, _ := open(t, tree(nil))
	_ = ws.CreateManifest(manifest.Spec{ID: "payments", Kind: "service", Summary: "Handles payments.", Stack: []string{"go"}})
	plan, _ := ws.Plan()
	dir := t.TempDir()

	if err := changeset.ApplyDir(dir, plan); err != nil {
		t.Fatal(err)
	}

	written, err := os.ReadFile(filepath.Join(dir, "service.yaml"))
	if err != nil || string(written) != string(plan.Files[0].Content) {
		t.Fatalf("written = %q, %v", written, err)
	}
	reopened, diags, err := sdkwriter.Open(os.DirFS(dir))
	if err != nil || diagnostic.HasErrors(diags) || reopened.Manifest().ID() != "payments" {
		t.Fatalf("the written file must open cleanly: %v %v", diags, err)
	}
}
