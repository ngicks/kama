package kama

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// VerEntry is the value of one module in the document VerLs results are
// written as and VerBump reads as input. The document is an object whose
// keys are the directories of the modules relative to the base directory,
// "." for the module at the base directory:
//
//	{
//	  "kamaruntime": {},
//	  "kamalib": {
//	    "ver": "v0.0.0-devel",
//	    "ver_src": "v0.0.0-devel",
//	    "update": true,
//	    "deps": ["kamaruntime"]
//	  }
//	}
//
// Every member may be omitted, so the document can be written by hand.
type VerEntry struct {
	// Ver is the version of the module: the greater of VerSrc and VerVcs,
	// or the one that exists. In input it is the version to set.
	Ver string `json:"ver,omitzero"`
	// VerSrc is the version in the source mark. Input ignores it.
	VerSrc string `json:"ver_src,omitzero"`
	// VerVcs is the highest version among the tags. Input ignores it.
	VerVcs string `json:"ver_vcs,omitzero"`
	// Update tells that the module changed since its highest tag, or has no
	// tag. In input it asks to bump the module by the target and
	// release flags, and Ver is not used as the new version.
	Update bool `json:"update,omitzero"`
	// Deps are the keys of the in-repo modules the module requires. Input
	// takes the order from go.mod and warns when they disagree.
	Deps []string `json:"deps,omitzero"`
	// Unknown captures the members that name no field.
	Unknown map[string]any `json:",embed"`
}

// Entry returns the entry of m in the document.
func (m VerModule) Entry() VerEntry {
	var e VerEntry

	if v, ok := m.Ver(); ok {
		e.Ver = v.String()
	}

	if m.HasSrc {
		e.VerSrc = m.Src.String()
	}

	if m.HasVcs {
		e.VerVcs = m.Vcs.String()
	}

	e.Update = m.Updated

	e.Deps = slices.Clone(m.Deps)

	return e
}

// MarshalVerDoc writes the document of modules, indented, with the keys in
// the order of modules and a trailing newline.
func MarshalVerDoc(modules []VerModule) ([]byte, error) {
	var buf bytes.Buffer

	enc := jsontext.NewEncoder(&buf, jsontext.WithIndent("  "))

	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}

	for _, m := range modules {
		if err := enc.WriteToken(jsontext.String(m.Dir)); err != nil {
			return nil, err
		}

		if err := json.MarshalEncode(enc, m.Entry()); err != nil {
			return nil, err
		}
	}

	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// ParseVerDoc decodes a document into its entries by key. It returns a
// warning for each member of an entry that names no field, with the key
// path of the member.
func ParseVerDoc(b []byte) (map[string]VerEntry, []error, error) {
	var doc map[string]VerEntry
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, nil, fmt.Errorf("parse the version document: %w", err)
	}

	var out []error

	for _, key := range slices.Sorted(maps.Keys(doc)) {
		for _, member := range slices.Sorted(maps.Keys(doc[key].Unknown)) {
			out = append(out, fmt.Errorf("the version document: unknown member %s.%s", key, member))
		}
	}

	return doc, out, nil
}

// readVerInput returns the document input gives: input itself when it
// starts with {, the standard input when it is -, else the file at the path
// input, read through the root of w.
func readVerInput(w workspace, input string, stdin io.Reader) ([]byte, error) {
	switch {
	case strings.HasPrefix(strings.TrimSpace(input), "{"):
		return []byte(input), nil
	case input == "-":
		if stdin == nil {
			stdin = os.Stdin
		}

		return io.ReadAll(stdin)
	}

	p := input
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(w.base, p)
		if err != nil {
			return nil, err
		}

		p = rel
	}

	b, err := w.root.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil, fmt.Errorf("read --input %s: %w", input, err)
	}

	return b, nil
}
