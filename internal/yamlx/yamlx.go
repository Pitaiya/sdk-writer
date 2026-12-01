// Package yamlx edits a YAML mapping by splicing text, so that everything the
// edit does not touch (comments, blank lines, quoting, key order) stays byte
// for byte as the user wrote it.
//
// Only top-level keys are edited. A key's block runs from its line to the last
// content line before the next top-level key; blank and comment-only lines
// after it belong to what follows and are kept. Comments inside a block that
// is rewritten are lost, except a comment at the end of a one-line value.
package yamlx

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrNotMapping is returned when the document's top level is not a mapping.
var ErrNotMapping = errors.New("top level must be a mapping")

// ErrFlowStyle is returned when editing a top-level mapping written in flow
// style (`{a: 1}`), where keys share lines.
var ErrFlowStyle = errors.New("top-level mapping in flow style cannot be edited")

// Doc is a YAML mapping kept as text.
type Doc struct {
	text string
	eol  string
	root *yaml.Node // the mapping node, nil for an empty document
}

// Parse reads src. An empty or comment-only document is an empty mapping.
func Parse(src []byte) (*Doc, error) {
	d := &Doc{text: string(src), eol: "\n"}
	if bytes.Contains(src, []byte("\r\n")) {
		d.eol = "\r\n"
	}
	if err := d.reparse(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Doc) reparse() error {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(d.text), &doc); err != nil {
		return err
	}
	d.root = nil
	if doc.Kind == 0 { // nothing but blanks and comments
		return nil
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return ErrNotMapping
	}
	d.root = doc.Content[0]
	return nil
}

// Bytes is the current text.
func (d *Doc) Bytes() []byte { return []byte(d.text) }

// Keys lists the top-level keys in order.
func (d *Doc) Keys() []string {
	if d.root == nil {
		return nil
	}
	keys := make([]string, 0, len(d.root.Content)/2)
	for i := 0; i < len(d.root.Content); i += 2 {
		keys = append(keys, d.root.Content[i].Value)
	}
	return keys
}

// Has reports whether the top-level key exists.
func (d *Doc) Has(key string) bool { return d.index(key) >= 0 }

// Node returns the value node of a key, or nil.
func (d *Doc) Node(key string) *yaml.Node {
	i := d.index(key)
	if i < 0 {
		return nil
	}
	return d.root.Content[i+1]
}

// Line is the 1-based line of a key, or 0 if absent.
func (d *Doc) Line(key string) int {
	i := d.index(key)
	if i < 0 {
		return 0
	}
	return d.root.Content[i].Line
}

// Decode reads the value of a key into out.
func (d *Doc) Decode(key string, out any) error {
	n := d.Node(key)
	if n == nil {
		return fmt.Errorf("key %q not found", key)
	}
	return n.Decode(out)
}

// Same reports whether the stored value of key encodes exactly like value.
func (d *Doc) Same(key string, value any) bool {
	n := d.Node(key)
	if n == nil {
		return false
	}
	var current any
	if err := n.Decode(&current); err != nil {
		return false
	}
	a, errA := render(key, current)
	b, errB := render(key, value)
	return errA == nil && errB == nil && a == b
}

// Set writes `key: value`. An existing block is replaced in place and a new key
// is appended at the end.
func (d *Doc) Set(key string, value any) error {
	if d.flow() {
		return ErrFlowStyle
	}
	block, err := render(key, value)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(d.text, "\n")
	if i := d.index(key); i >= 0 {
		start, end := d.blockRange(i, lines)
		block = withTrailingComment(block, d.root.Content[i+1].LineComment)
		lines = splice(lines, start, end, d.toLines(block))
	} else {
		if d.text != "" && !strings.HasSuffix(d.text, "\n") {
			lines[len(lines)-1] += d.eol
		}
		lines = append(lines, d.toLines(block)...)
	}
	return d.replaceText(strings.Join(lines, ""))
}

// Delete removes a key and its block. It is a no-op for an absent key.
func (d *Doc) Delete(key string) error {
	if d.flow() {
		return ErrFlowStyle
	}
	i := d.index(key)
	if i < 0 {
		return nil
	}
	lines := strings.SplitAfter(d.text, "\n")
	start, end := d.blockRange(i, lines)
	return d.replaceText(strings.Join(splice(lines, start, end, nil), ""))
}

func (d *Doc) replaceText(text string) error {
	previous := d.text
	d.text = text
	if err := d.reparse(); err != nil {
		d.text = previous
		_ = d.reparse()
		return err
	}
	return nil
}

func (d *Doc) flow() bool {
	return d.root != nil && d.root.Style&yaml.FlowStyle != 0
}

func (d *Doc) index(key string) int {
	if d.root == nil {
		return -1
	}
	for i := 0; i < len(d.root.Content); i += 2 {
		if d.root.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// blockRange returns the [start, end) line indexes of the block of the key at
// content index i.
func (d *Doc) blockRange(i int, lines []string) (int, int) {
	start := d.root.Content[i].Line - 1
	end := len(lines)
	if next := i + 2; next < len(d.root.Content) {
		end = d.root.Content[next].Line - 1
	}
	for end > start+1 && isBlankOrComment(lines[end-1]) {
		end--
	}
	return start, end
}

func isBlankOrComment(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "#")
}

func splice(lines []string, start, end int, with []string) []string {
	out := make([]string, 0, len(lines)-(end-start)+len(with))
	out = append(out, lines[:start]...)
	out = append(out, with...)
	return append(out, lines[end:]...)
}

// toLines turns a rendered block into lines that end with the document's own
// line ending.
func (d *Doc) toLines(block string) []string {
	parts := strings.SplitAfter(strings.ReplaceAll(block, "\n", d.eol), "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// withTrailingComment keeps the comment at the end of a one-line value.
func withTrailingComment(block, comment string) string {
	trimmed := strings.TrimSuffix(block, "\n")
	if comment == "" || strings.Contains(trimmed, "\n") {
		return block
	}
	return trimmed + " " + comment + "\n"
}

// render encodes `key: value` with two-space indentation.
func render(key string, value any) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(map[string]any{key: value}); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}
