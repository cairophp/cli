// Package yamledit changes a few values of cairo.yml in place: the file is
// the developer's, so every line that the change is not about stays as it
// was, with its comments and blank lines. Only the top-level entry that
// changes is written again.
package yamledit

import (
	"bytes"
	"fmt"
	"github.com/cairophp/cli/internal/atomicfile"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// File is a YAML document being edited.
type File struct {
	path  string
	lines []string // the text; the last is "" when it ends with a newline
	doc   yaml.Node
}

// Open reads the document at path.
func Open(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &File{path: path, lines: strings.Split(string(data), "\n")}
	if err := f.parse(); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) parse() error {
	f.doc = yaml.Node{}
	if err := yaml.Unmarshal([]byte(strings.Join(f.lines, "\n")), &f.doc); err != nil {
		return fmt.Errorf("%s: %w", f.path, err)
	}
	if len(f.doc.Content) == 0 {
		f.doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if f.root().Kind != yaml.MappingNode {
		return fmt.Errorf("%s: not a mapping of settings", f.path)
	}
	return nil
}

func (f *File) root() *yaml.Node { return f.doc.Content[0] }

// SetString sets the top-level key to a quoted string, in its place when
// the file has it and at the end otherwise.
func (f *File) SetString(key, value string) error {
	v := entry(f.root(), key, yaml.ScalarNode)
	v.Kind, v.Tag, v.Value, v.Style = yaml.ScalarNode, "!!str", value, yaml.DoubleQuotedStyle
	v.Content = nil
	return f.write(key)
}

// List is the strings of the list at section.key ("build", "pecl").
func (f *File) List(section, key string) []string {
	s := find(f.root(), section)
	if s == nil || s.Kind != yaml.MappingNode {
		return nil
	}
	l := find(s, key)
	if l == nil || l.Kind != yaml.SequenceNode {
		return nil
	}
	var out []string
	for _, n := range l.Content {
		out = append(out, n.Value)
	}
	return out
}

// SetList sets the list at section.key, or removes the key when values is
// empty (and the section with it when nothing else is in it).
func (f *File) SetList(section, key string, values []string) error {
	if len(values) == 0 {
		return f.removeKey(section, key)
	}
	l, err := f.list(section, key)
	if err != nil {
		return err
	}
	l.Kind, l.Tag, l.Value, l.Style = yaml.SequenceNode, "!!seq", "", 0
	l.Content = nil
	for _, v := range values {
		l.Content = append(l.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	return f.write(section)
}

// Append adds v, written as YAML (a struct by its yaml tags), at the end of
// the list at section.key; the items before it stay as they are.
func (f *File) Append(section, key string, v any) error {
	var n yaml.Node
	if err := n.Encode(v); err != nil {
		return err
	}
	l, err := f.list(section, key)
	if err != nil {
		return err
	}
	if l.Kind != yaml.SequenceNode {
		l.Kind, l.Tag, l.Value, l.Style = yaml.SequenceNode, "!!seq", "", 0
	}
	l.Content = append(l.Content, &n)
	return f.write(section)
}

// Drop removes the items of the list at section.key whose index drop
// names, and the key when none is left (the section with it when nothing
// else is in it).
func (f *File) Drop(section, key string, drop func(i int) bool) error {
	s := find(f.root(), section)
	if s == nil || s.Kind != yaml.MappingNode {
		return nil
	}
	l := find(s, key)
	if l == nil || l.Kind != yaml.SequenceNode {
		return nil
	}
	var kept []*yaml.Node
	for i, n := range l.Content {
		if !drop(i) {
			kept = append(kept, n)
		}
	}
	switch len(kept) {
	case len(l.Content):
		return nil
	case 0:
		return f.removeKey(section, key)
	}
	l.Content = kept
	return f.write(section)
}

// list is the node of the list at section.key, made where there is none.
func (f *File) list(section, key string) (*yaml.Node, error) {
	s := entry(f.root(), section, yaml.MappingNode)
	if s.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: %s is not a section", f.path, section)
	}
	l := entry(s, key, yaml.SequenceNode)
	if l.Kind != yaml.SequenceNode && !(l.Kind == yaml.ScalarNode && l.Tag == "!!null") {
		return nil, fmt.Errorf("%s: %s.%s is not a list", f.path, section, key)
	}
	return l, nil
}

// removeKey removes section.key, and the section when nothing else is in it.
func (f *File) removeKey(section, key string) error {
	s := find(f.root(), section)
	if s == nil {
		return nil
	}
	remove(s, key)
	if len(s.Content) == 0 {
		return f.drop(section)
	}
	return f.write(section)
}

// Save writes the document back, whole or not at all.
func (f *File) Save() error {
	return atomicfile.Write(f.path, []byte(strings.Join(f.lines, "\n")), 0o644)
}

// write puts the top-level entry key, as the document has it now, in the
// place of its lines, or at the end of the file when it is new.
func (f *File) write(key string) error {
	root := f.root()
	i := index(root, key)
	k, v := root.Content[i], root.Content[i+1]
	// The comments above the key and after the entry stay in the text.
	head, foot := k.HeadComment, k.FootComment
	k.HeadComment, k.FootComment = "", ""
	block, err := encode(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{k, v}})
	k.HeadComment, k.FootComment = head, foot
	if err != nil {
		return err
	}
	if k.Line == 0 { // new: at the end, after a blank line
		end := len(f.lines)
		for end > 0 && strings.TrimSpace(f.lines[end-1]) == "" {
			end--
		}
		f.lines = append(append(f.lines[:end:end], ""), append(block, "")...)
		return f.parse()
	}
	start, end := f.span(i)
	f.lines = slices.Concat(f.lines[:start], block, f.lines[end:])
	return f.parse()
}

// drop removes the top-level entry key, with the comment lines right above
// it.
func (f *File) drop(key string) error {
	start, end := f.span(index(f.root(), key))
	for start > 0 && strings.HasPrefix(f.lines[start-1], "#") {
		start--
	}
	if start > 0 && strings.TrimSpace(f.lines[start-1]) == "" && (end == len(f.lines) || strings.TrimSpace(f.lines[end]) == "") {
		start--
	}
	f.lines = slices.Concat(f.lines[:start], f.lines[end:])
	return f.parse()
}

// span is the lines of the top-level entry i: from its key to the next
// entry, less the blank lines and the comments of the top level before it.
func (f *File) span(i int) (start, end int) {
	root := f.root()
	start, end = root.Content[i].Line-1, len(f.lines)
	if i+2 < len(root.Content) {
		end = root.Content[i+2].Line - 1
	}
	for end > start+1 && (strings.TrimSpace(f.lines[end-1]) == "" || strings.HasPrefix(f.lines[end-1], "#")) {
		end--
	}
	return start, end
}

func encode(n *yaml.Node) ([]string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(buf.String(), "\n"), "\n"), nil
}

func index(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func find(m *yaml.Node, key string) *yaml.Node {
	if i := index(m, key); i >= 0 {
		return m.Content[i+1]
	}
	return nil
}

// entry returns the value of key in m, adding it as a node of kind when
// m has none.
func entry(m *yaml.Node, key string, kind yaml.Kind) *yaml.Node {
	if v := find(m, key); v != nil {
		return v
	}
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	v := &yaml.Node{Kind: kind}
	m.Content = append(m.Content, k, v)
	return v
}

func remove(m *yaml.Node, key string) {
	if i := index(m, key); i >= 0 {
		m.Content = slices.Delete(m.Content, i, i+2)
	}
}
