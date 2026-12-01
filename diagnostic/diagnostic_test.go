package diagnostic

import "testing"

func TestStringIncludesTheLineWhenThereIsOne(t *testing.T) {
	withLine := Diagnostic{Path: "service.yaml", Line: 3, Severity: Error, Message: "bad"}
	without := Diagnostic{Path: "service.yaml", Severity: Warning, Message: "careful"}

	if got := withLine.String(); got != "service.yaml:3: error: bad" {
		t.Fatalf("String = %q", got)
	}
	if got := without.String(); got != "service.yaml: warning: careful" {
		t.Fatalf("String = %q", got)
	}
}

func TestHasErrorsIgnoresWarnings(t *testing.T) {
	if HasErrors(nil) || HasErrors([]Diagnostic{{Severity: Warning}}) {
		t.Fatal("warnings are not errors")
	}
	if !HasErrors([]Diagnostic{{Severity: Warning}, {Severity: Error}}) {
		t.Fatal("an error must be detected")
	}
}
