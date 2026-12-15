// Package model holds targets whose partial values capture unknown
// members at several depths.
package model

import (
	"maps"
	"slices"

	"github.com/ngicks/option/opt"
)

// Root holds a fallback of its own and every shape of value that captures
// unknown members.
//
//kama:partial
type Root struct {
	Name string `json:"name"`
	// Leaf maps to und.Und[LeafPartial], and so does LeafPtr.
	Leaf    Leaf  `json:"leaf"`
	LeafPtr *Leaf `json:"leaf_ptr"`
	// Self closes a cycle and maps to und.Und[*RootPartial].
	Self    *Root     `json:"self"`
	Leaves  Leaves    `json:"leaves"`
	ByName  LeafMap   `json:"by_name"`
	ById    LeafIdMap `json:"by_id"`
	Skipped Leaf      `json:"-"`
	// Inlined is embedded without a json name, so encoders inline its
	// members.
	Inlined
	// Tagged is embedded with a json name, so it is a member of its own.
	Tagged `json:"tagged"`
	// Reporter, Reporters and Ptrs are held whole and report through their
	// UnknownKeys methods.
	Reporter  opt.Option[Reporter]   `json:"reporter"`
	Reporters []Reporter             `json:"reporters"`
	Ptrs      map[string]PtrReporter `json:"ptrs"`
	Direct    PtrReporter            `json:"direct"`
	Nested    [][]Reporter           `json:"nested"`
	Unknown   map[string]any         `json:",embed"`
	unexp     Leaf
	Plain     Plain `json:"plain"`
}

// Leaf captures unknown members.
type Leaf struct {
	Value   int            `json:"value"`
	Unknown map[string]any `json:",embed"`
}

// Leaves is a slice target.
type Leaves []Leaf

// LeafMap is a map target with string keys.
type LeafMap map[string]Leaf

// LeafIdMap is a map target with integer keys.
type LeafIdMap map[int]Leaf

// Inlined is embedded in Root without a json name.
type Inlined struct {
	Note    string         `json:"note"`
	Unknown map[string]any `json:",embed"`
}

// Tagged is embedded in Root with a json name.
type Tagged struct {
	Label   string         `json:"label"`
	Unknown map[string]any `json:",embed"`
}

// Plain captures no unknown member at any depth.
type Plain struct {
	A int    `json:"a"`
	B []int  `json:"b"`
	C *Plain `json:"c"`
}

// Reporter is held whole and reports its unknown members through a method
// of its value.
//
//kama:partial ignore
type Reporter struct {
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys returns the keys of r.Unknown in key order.
func (r Reporter) UnknownKeys() [][]string { return keyPaths(r.Unknown) }

// PtrReporter is held whole and reports its unknown members through a
// method of its pointer.
//
//kama:partial ignore
type PtrReporter struct {
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys returns the keys of r.Unknown in key order.
func (r *PtrReporter) UnknownKeys() [][]string { return keyPaths(r.Unknown) }

func keyPaths(m map[string]any) [][]string {
	var out [][]string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, []string{k})
	}

	return out
}
