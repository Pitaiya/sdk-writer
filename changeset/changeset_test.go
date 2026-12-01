package changeset

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEmpty(t *testing.T) {
	if !(ChangeSet{}).Empty() {
		t.Fatal("a zero ChangeSet is empty")
	}
	if (ChangeSet{Files: []FileChange{{Path: "a", Op: Create}}}).Empty() {
		t.Fatal("a ChangeSet with files is not empty")
	}
}

func TestValidateRejectsUnsafePathsAndUnknownOperations(t *testing.T) {
	for _, p := range []string{"", ".", "/etc/passwd", "../up", "a/../../up", "a//b", "a/./b", `a\b`, "dir/"} {
		err := ChangeSet{Files: []FileChange{{Path: p, Op: Create}}}.Validate()
		if !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("path %q: %v", p, err)
		}
	}
	if err := (ChangeSet{Files: []FileChange{{Path: "a", Op: "rename"}}}).Validate(); err == nil {
		t.Fatal("an unknown operation must be rejected")
	}
	if err := (ChangeSet{Files: []FileChange{{Path: "docs/a.md", Op: Update}}}).Validate(); err != nil {
		t.Fatalf("a clean path must be accepted: %v", err)
	}
}

func TestApplyDirCreatesUpdatesAndDeletes(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "old.md", "old")
	mustWrite(t, dir, "keep.md", "before")

	err := ApplyDir(dir, ChangeSet{Files: []FileChange{
		{Path: "docs/new.md", Op: Create, Content: []byte("new")},
		{Path: "keep.md", Op: Update, Content: []byte("after")},
		{Path: "old.md", Op: Delete},
		{Path: "never-existed.md", Op: Delete},
	}})
	if err != nil {
		t.Fatal(err)
	}

	if read(t, dir, "docs/new.md") != "new" || read(t, dir, "keep.md") != "after" {
		t.Fatal("create or update did not write the content")
	}
	if _, err := os.Stat(filepath.Join(dir, "old.md")); !os.IsNotExist(err) {
		t.Fatal("old.md must be gone")
	}
}

func TestApplyDirChecksEverythingBeforeWriting(t *testing.T) {
	dir := t.TempDir()

	err := ApplyDir(dir, ChangeSet{Files: []FileChange{
		{Path: "ok.md", Op: Create, Content: []byte("x")},
		{Path: "../escape.md", Op: Create, Content: []byte("x")},
	}})

	if !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("ApplyDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ok.md")); !os.IsNotExist(err) {
		t.Fatal("nothing may be written when one path is invalid")
	}
}

func TestApplyDirFailsOnAMissingDirectory(t *testing.T) {
	err := ApplyDir(filepath.Join(t.TempDir(), "missing"), ChangeSet{Files: []FileChange{{Path: "a", Op: Create}}})

	if err == nil {
		t.Fatal("a missing directory must fail")
	}
}

func mustWrite(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
