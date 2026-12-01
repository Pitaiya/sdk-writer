// Package diagnostic describes problems found while reading or changing files.
// Reading is tolerant: problems are reported, not raised as errors.
package diagnostic

import "fmt"

// Severity tells whether a problem makes a file invalid or only deserves
// attention.
type Severity string

const (
	// Error is a problem that makes a file invalid.
	Error Severity = "error"
	// Warning is a problem that is reported but never blocks.
	Warning Severity = "warning"
)

// Diagnostic is one problem in one file.
type Diagnostic struct {
	Path     string
	Line     int // 1-based; 0 when the problem is not tied to a line
	Severity Severity
	Message  string
}

func (d Diagnostic) String() string {
	if d.Line > 0 {
		return fmt.Sprintf("%s:%d: %s: %s", d.Path, d.Line, d.Severity, d.Message)
	}
	return fmt.Sprintf("%s: %s: %s", d.Path, d.Severity, d.Message)
}

// HasErrors reports whether any diagnostic is an error.
func HasErrors(list []Diagnostic) bool {
	for _, d := range list {
		if d.Severity == Error {
			return true
		}
	}
	return false
}
