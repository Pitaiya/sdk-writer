package note

import (
	"embed"
	"fmt"
	"strings"
	"text/template"
)

// The body of a new document comes from a template per type. Only the body: the
// frontmatter is always written by the YAML encoder, which quotes and escapes
// values, because filling YAML with a text template breaks on a title with a
// colon, a quote or a line break.
//
//go:embed templates/*.md.tmpl
var templateFiles embed.FS

var bodies = template.Must(template.New("bodies").ParseFS(templateFiles, "templates/*.md.tmpl"))

// bodyData is what the templates can use. Naming a field it lacks fails when the/n// template runs, which the golden tests cover for every type.
type bodyData struct {
	ID        string
	Title     string
	Service   string
	Alerts    []string
	Interface string
	Direction string
	SpecPath  string
}

// renderBody returns the text that follows the closing fence of a new document:
// spec.Body when given, otherwise the template of the type. It always starts
// with a blank line and ends with one line break, and uses \n.
func renderBody(spec Spec) (string, error) {
	text := strings.ReplaceAll(spec.Body, "\r\n", "\n")
	if spec.Body == "" {
		var b strings.Builder
		data := bodyData{
			ID: spec.ID, Title: spec.Title, Service: spec.Service, Alerts: spec.Alerts,
			Interface: spec.Interface, Direction: string(spec.Direction), SpecPath: spec.SpecPath,
		}
		if err := bodies.ExecuteTemplate(&b, string(spec.Type)+".md.tmpl", data); err != nil {
			return "", fmt.Errorf("rendering the body of %s: %w", spec.ID, err)
		}
		text = b.String()
	}
	return "\n" + strings.Trim(text, "\n") + "\n", nil
}
