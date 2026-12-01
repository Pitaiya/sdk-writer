package yamlx

import (
	"errors"
	"strings"
	"testing"
)

const sample = `# Service manifest, edited by hand.
schema_version: 1

id: payments # stable id
kind: service

# What it does.
summary: Handles payments.
stack:
  - go
  # the rest is optional
  - postgres

dependencies:
  - db
`

func mustParse(t *testing.T, src string) *Doc {
	t.Helper()
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return d
}

func TestUntouchedDocumentIsByteIdentical(t *testing.T) {
	if got := string(mustParse(t, sample).Bytes()); got != sample {
		t.Fatalf("Bytes changed the text:\n%s", got)
	}
}

func TestKeysHasLineAndDecode(t *testing.T) {
	d := mustParse(t, sample)

	if got := strings.Join(d.Keys(), ","); got != "schema_version,id,kind,summary,stack,dependencies" {
		t.Fatalf("Keys = %s", got)
	}
	if !d.Has("kind") || d.Has("missing") {
		t.Fatal("Has is wrong")
	}
	if d.Line("id") != 4 || d.Line("missing") != 0 {
		t.Fatalf("Line(id) = %d", d.Line("id"))
	}
	var stack []string
	if err := d.Decode("stack", &stack); err != nil || len(stack) != 2 {
		t.Fatalf("Decode stack = %v, %v", stack, err)
	}
	if err := d.Decode("missing", &stack); err == nil {
		t.Fatal("Decode of a missing key must fail")
	}
	if d.Node("missing") != nil {
		t.Fatal("Node of a missing key must be nil")
	}
}

func TestSetReplacesOnlyTheBlockOfTheKey(t *testing.T) {
	d := mustParse(t, sample)

	if err := d.Set("summary", "Handles payments and refunds."); err != nil {
		t.Fatal(err)
	}

	want := strings.Replace(sample, "summary: Handles payments.", "summary: Handles payments and refunds.", 1)
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetReplacesAListBlockAndKeepsWhatFollows(t *testing.T) {
	d := mustParse(t, sample)

	if err := d.Set("stack", []string{"go", "redis"}); err != nil {
		t.Fatal(err)
	}

	want := strings.Replace(sample, "stack:\n  - go\n  # the rest is optional\n  - postgres\n", "stack:\n  - go\n  - redis\n", 1)
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetKeepsTheCommentAtTheEndOfAOneLineValue(t *testing.T) {
	d := mustParse(t, sample)

	if err := d.Set("id", "billing"); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(d.Bytes()), "id: billing # stable id\n") {
		t.Fatalf("comment lost:\n%s", d.Bytes())
	}
}

func TestSetAppendsANewKeyAtTheEnd(t *testing.T) {
	d := mustParse(t, sample)

	if err := d.Set("criticality", "high"); err != nil {
		t.Fatal(err)
	}

	if got := string(d.Bytes()); got != sample+"criticality: high\n" {
		t.Fatalf("got:\n%s", got)
	}
}

func TestSetAppendsToADocumentWithoutTrailingNewline(t *testing.T) {
	d := mustParse(t, "id: a\nkind: app")

	if err := d.Set("summary", "x"); err != nil {
		t.Fatal(err)
	}

	if got := string(d.Bytes()); got != "id: a\nkind: app\nsummary: x\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSetRewritesTheLastBlockWithoutTrailingNewline(t *testing.T) {
	d := mustParse(t, "id: a\nkind: app")

	if err := d.Set("kind", "service"); err != nil {
		t.Fatal(err)
	}

	if got := string(d.Bytes()); got != "id: a\nkind: service\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSetWritesNestedMappings(t *testing.T) {
	d := mustParse(t, "id: a\n")

	if err := d.Set("context", map[string]any{"docs_dir": "docs"}); err != nil {
		t.Fatal(err)
	}

	if got := string(d.Bytes()); got != "id: a\ncontext:\n  docs_dir: docs\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSetOnAnEmptyAndACommentOnlyDocument(t *testing.T) {
	for _, src := range []string{"", "# nothing here\n"} {
		d := mustParse(t, src)

		if err := d.Set("id", "a"); err != nil {
			t.Fatal(err)
		}

		if got := string(d.Bytes()); got != src+"id: a\n" {
			t.Fatalf("from %q got %q", src, got)
		}
	}
}

func TestDeleteRemovesTheBlockAndKeepsTheRest(t *testing.T) {
	d := mustParse(t, sample)

	if err := d.Delete("stack"); err != nil {
		t.Fatal(err)
	}

	want := strings.Replace(sample, "stack:\n  - go\n  # the rest is optional\n  - postgres\n", "", 1)
	if got := string(d.Bytes()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if err := d.Delete("missing"); err != nil {
		t.Fatalf("deleting a missing key must be a no-op: %v", err)
	}
}

func TestEditsKeepCRLFLineEndings(t *testing.T) {
	d := mustParse(t, "id: a\r\nstack:\r\n  - go\r\n")

	if err := d.Set("stack", []string{"go", "redis"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("kind", "app"); err != nil {
		t.Fatal(err)
	}

	got := string(d.Bytes())
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("mixed line endings: %q", got)
	}
	if got != "id: a\r\nstack:\r\n  - go\r\n  - redis\r\nkind: app\r\n" {
		t.Fatalf("got %q", got)
	}
}

func TestSameComparesTheEncodedValue(t *testing.T) {
	d := mustParse(t, sample)

	if !d.Same("stack", []string{"go", "postgres"}) {
		t.Fatal("equal list reported as different")
	}
	if d.Same("stack", []string{"go"}) {
		t.Fatal("different list reported as equal")
	}
	if !d.Same("schema_version", 1) {
		t.Fatal("equal integer reported as different")
	}
	if d.Same("missing", "x") {
		t.Fatal("a missing key is never the same")
	}
}

func TestParseRejectsWhatIsNotAMapping(t *testing.T) {
	if _, err := Parse([]byte("- a\n- b\n")); !errors.Is(err, ErrNotMapping) {
		t.Fatalf("list: %v", err)
	}
	if _, err := Parse([]byte("id: [unclosed\n")); err == nil {
		t.Fatal("malformed YAML must fail")
	}
}

func TestFlowStyleMappingCanBeReadButNotEdited(t *testing.T) {
	d := mustParse(t, "{id: a, kind: app}\n")

	if !d.Has("id") {
		t.Fatal("flow mapping must be readable")
	}
	if err := d.Set("id", "b"); !errors.Is(err, ErrFlowStyle) {
		t.Fatalf("Set: %v", err)
	}
	if err := d.Delete("id"); !errors.Is(err, ErrFlowStyle) {
		t.Fatalf("Delete: %v", err)
	}
}

func TestEverythingOutsideTheEditedBlockIsPreserved(t *testing.T) {
	lines := strings.SplitAfter(sample, "\n")
	for _, key := range []string{"schema_version", "id", "kind", "summary", "stack", "dependencies"} {
		d := mustParse(t, sample)
		start := d.Line(key) - 1
		if err := d.Set(key, "x"); err != nil {
			t.Fatal(err)
		}
		got := strings.SplitAfter(string(d.Bytes()), "\n")

		for i := 0; i < start; i++ {
			if got[i] != lines[i] {
				t.Fatalf("editing %s changed line %d before the block: %q", key, i+1, got[i])
			}
		}
		tail := len(lines) - 1
		for tail > start && isBlankOrComment(lines[tail]) {
			tail--
		}
		if !strings.HasSuffix(string(d.Bytes()), strings.Join(lines[tail+1:], "")) {
			t.Fatalf("editing %s changed what follows the block", key)
		}
	}
}

func TestSetIsIdempotent(t *testing.T) {
	d := mustParse(t, sample)
	if err := d.Set("stack", []string{"go", "redis"}); err != nil {
		t.Fatal(err)
	}
	once := string(d.Bytes())

	if err := d.Set("stack", []string{"go", "redis"}); err != nil {
		t.Fatal(err)
	}

	if string(d.Bytes()) != once {
		t.Fatalf("second Set changed the text:\n%s", d.Bytes())
	}
}
