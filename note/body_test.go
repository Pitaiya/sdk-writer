package note

import (
	"errors"
	"strings"
	"testing"

	"github.com/Pitaiya/sdk-writer/internal/golden"
)

func TestRunbookTemplateListsEveryAlert(t *testing.T) {
	d, err := New("docs/rb.md", Spec{ID: "rb", Type: Runbook, Title: "Runbook", Service: "payments", Alerts: []string{"high-error-rate", "queue-lag"}})
	if err != nil {
		t.Fatal(err)
	}

	golden.Assert(t, "testdata/new-runbook-two-alerts.golden.md", string(d.Bytes()))
}

func TestInterfaceTemplateWithoutASpecAndForAConsumedInterface(t *testing.T) {
	d, err := New("docs/api.md", Spec{ID: "api", Type: InterfaceDoc, Title: "Billing API", Service: "payments", Interface: "billing-api", Direction: Consumes})
	if err != nil {
		t.Fatal(err)
	}

	golden.Assert(t, "testdata/new-interface-consumes.golden.md", string(d.Bytes()))
}

func TestACustomBodyIsUsedInsteadOfTheTemplateAndNormalized(t *testing.T) {
	d, err := New("docs/a.md", Spec{ID: "a", Type: ServiceDoc, Title: "A", Service: "s", Body: "\n\nCustom text\r\nsecond line\n\n\n"})
	if err != nil {
		t.Fatal(err)
	}

	if got := string(d.Bytes()); !strings.HasSuffix(got, "---\n\nCustom text\nsecond line\n") {
		t.Fatalf("body = %q", got)
	}
	if strings.Contains(string(d.Bytes()), "O que o serviço faz") {
		t.Fatal("the template must not be used when a body is given")
	}
}

func TestTemplateSyntaxInAValueStaysLiteral(t *testing.T) {
	title := "{{ .ID }} and {{ template \"x\" }}"

	d, err := New("docs/a.md", Spec{ID: "a", Type: ServiceDoc, Title: title, Service: "s"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(d.Bytes()), "# "+title+"\n") {
		t.Fatalf("a value must be inserted as text, not interpreted:\n%s", d.Bytes())
	}
}

func TestSpecialCharactersInAValueNeverBreakTheFrontmatter(t *testing.T) {
	titles := []string{
		`Rate: "high" # not a comment`,
		"- starts with a dash",
		"'quoted'",
		": leading colon",
		"a: b: c",
		"*star* & &anchor !tag",
		"true",
		"123",
		"null",
		"---",
		"[flow, style]",
		"{map: style}",
		"tab\there",
		"ünïcode and emoji 🚀",
	}
	for _, title := range titles {
		d, err := New("docs/a.md", Spec{ID: "a", Type: ServiceDoc, Title: title, Service: "s", Tags: []string{title}, Owners: []string{title}})
		if err != nil {
			t.Fatalf("%q: %v", title, err)
		}

		back, err := Parse("docs/a.md", d.Bytes())
		if err != nil {
			t.Fatalf("%q: the file written must parse back: %v\n%s", title, err, d.Bytes())
		}
		if back.Title() != title || len(back.Tags()) != 1 || back.Tags()[0] != title || back.Owners()[0] != title {
			t.Fatalf("%q came back as %q %v %v", title, back.Title(), back.Tags(), back.Owners())
		}
		if errs := errorsOf(back.Validate()); len(errs) != 0 {
			t.Fatalf("%q: %v", title, errs)
		}
	}
}

func TestNewRejectsAMultiLineAlertOrInterfaceName(t *testing.T) {
	valid := Spec{ID: "a", Type: Runbook, Title: "A", Service: "s", Alerts: []string{"ok"}}

	bad := valid
	bad.Alerts = []string{"two\nlines"}
	if _, err := New("a.md", bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("alert: %v", err)
	}
	iface := Spec{ID: "a", Type: InterfaceDoc, Title: "A", Service: "s", Interface: "x\ny", Direction: Exposes}
	if _, err := New("a.md", iface); !errors.Is(err, ErrInvalid) {
		t.Fatalf("interface: %v", err)
	}
}
