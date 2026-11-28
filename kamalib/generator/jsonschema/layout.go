package jsonschema

import (
	"fmt"
	"go/types"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/importdecl"
	"github.com/ngicks/kama/kamalib/pkg/jsonschema"
)

// placement is where the declarations of one document go. Options.place
// computes it from the options and the files of the out whenever a writer
// asks, and the writer drops it after use.
type placement struct {
	// File is the Go file of the declarations, slash-separated and relative
	// to the root of the out.
	File string
	// Package is the name of the package of the directory of File.
	Package string
	// Path is the import path of that package. A run without
	// Options.place spells only its own package and takes the package name.
	Path string
	// Schema names the schema file of the document, as the header of File
	// records it.
	Schema string
}

// placeOf returns the placement of the document of the key uri, the root
// itself for a run without Options.place.
func placeOf(doc *jsonschema.Schema, opts Options, uri string) (placement, error) {
	if opts.place != nil {
		return opts.place(doc, uri)
	}

	dir := opts.Dir
	if dir == "" {
		file, _, _ := strings.Cut(opts.Schema, "#")
		dir = path.Dir(file)
	}

	return placement{
		File:    filepath.ToSlash(naming.SourceFile(path.Join(dir, opts.Package+".go"))),
		Package: opts.Package,
		Path:    opts.Package,
		Schema:  opts.Schema,
	}, nil
}

// documentKeys returns the keys of the documents of doc, sorted, or the
// key "" of the root itself for a run without Options.place.
func documentKeys(doc *jsonschema.Schema, opts Options) []string {
	if opts.place == nil {
		return []string{""}
	}

	return opiter.WrapSeq(slices.Values(doc.Defs)).
		Map(func(d jsonschema.NamedSchema) string { return d.Name }).
		Collect(slices.Sorted)
}

// documentsIn returns the keys of the documents placed in the package at
// pkgPath, sorted.
func documentsIn(doc *jsonschema.Schema, opts Options, pkgPath string) []string {
	return opiter.WrapSeq(slices.Values(documentKeys(doc, opts))).
		Filter(func(uri string) bool {
			pl, err := placeOf(doc, opts, uri)
			return err == nil && pl.Path == pkgPath
		}).
		CollectSlice()
}

// packagesOf returns the placement of the first document of each package
// documents are placed in, sorted by import path.
func packagesOf(doc *jsonschema.Schema, opts Options) ([]placement, error) {
	byPath := map[string]placement{}

	for _, uri := range documentKeys(doc, opts) {
		pl, err := placeOf(doc, opts, uri)
		if err != nil {
			return nil, err
		}

		if _, ok := byPath[pl.Path]; !ok {
			byPath[pl.Path] = pl
		}
	}

	return opiter.WrapSeq2(opiter.MapsSorted(byPath)).
		OmitF().
		CollectSlice(), nil
}

// ownerDocument returns the key of the document the schema at ptr lies in
// under $defs of the root, or "" for the root.
func ownerDocument(ptr string) string {
	rest, ok := strings.CutPrefix(ptr, "/$defs/")
	if !ok {
		return ""
	}

	key, _, _ := strings.Cut(rest, "/")

	return unescape(key)
}

// owns reports whether the declarations of the schema at ptr go to the
// file of the document of the key uri.
func owns(opts Options, uri, ptr string) bool {
	return opts.place == nil || ownerDocument(ptr) == uri
}

// packageOf returns the import path of the package the schema at ptr
// declares into.
func packageOf(doc *jsonschema.Schema, opts Options, ptr string) (string, error) {
	pl, err := placeOf(doc, opts, ownerDocument(ptr))
	return pl.Path, err
}

// declaredType spells the type the schema at ptr declares, qualified by
// its package where the text lands in another one.
func declaredType(c genCtx, doc *jsonschema.Schema, opts Options, ptr string) (string, error) {
	name, err := typeName(doc, opts, ptr)
	if err != nil || opts.place == nil {
		return name, err
	}

	p, err := packageOf(doc, opts, ptr)
	if err != nil {
		return "", err
	}

	return q(p, name)(c)
}

// refTypeArg returns the type the schema at target declares as ref and
// decode take it in a directive of the declaration of the schema at decl:
// qualified by the import path of its package when that is not the package
// of decl.
func refTypeArg(doc *jsonschema.Schema, opts Options, decl, target string) (string, error) {
	t, err := typeName(doc, opts, target)
	if err != nil || opts.place == nil {
		return t, err
	}

	from, err := packageOf(doc, opts, decl)
	if err != nil {
		return "", err
	}

	to, err := packageOf(doc, opts, target)
	if err != nil || from == to {
		return t, err
	}

	return to + "." + t, nil
}

// bodyLocals are the locals the generated bodies spell by fixed names,
// which the name of an import must not take.
var bodyLocals = []string{
	"a", "b", "base", "c", "d", "dec", "depth", "dst", "e", "enc", "err", "errs", "f", "failed",
	"found", "i", "j", "k", "kept", "leaf", "m", "n", "name", "o", "ok", "out", "p", "r", "raw",
	"s", "se", "seen", "str", "t", "tok", "tokens", "u", "v", "value", "vs", "vt", "w",
}

// newImports returns the imports of a file of the package name at path
// that know the packages generated code imports and the packages of the
// documents of doc. Spelling a name of one records it as used. A missing
// import takes no name of bodyLocals and of the types the package declares.
func newImports(doc *jsonschema.Schema, opts Options, path, name string) (*importdecl.Map, error) {
	known := opiter.SlicesValues([]string{
		"bytes", "errors", "fmt", "io", "iter", "slices", "strconv", "strings",
	}).
		Map(func(path string) *types.Package { return types.NewPackage(path, path) }).
		CollectSlice()

	known = append(known,
		types.NewPackage(jsontextPath, "jsontext"),
		types.NewPackage(jsonPath, "json"),
		// encoding/json is named json too, which jsonPath takes.
		types.NewPackage(jsonv1Path, "jsonv1"),
		types.NewPackage(validPath, "validator"),
		types.NewPackage(rawjsonPath, "rawjson"),
		types.NewPackage(wirePath, "wire"),
		types.NewPackage(optPath, "opt"),
		types.NewPackage(undPath, "und"),
	)

	reserved := slices.Clone(bodyLocals)

	if opts.place != nil {
		pkgs := map[string]string{}

		for _, uri := range documentKeys(doc, opts) {
			if pl, err := opts.place(doc, uri); err == nil {
				pkgs[pl.Path] = pl.Package
			}
		}

		for _, p := range slices.Sorted(maps.Keys(pkgs)) {
			known = append(known, types.NewPackage(p, pkgs[p]))
		}

		for ptr := range schemas(doc) {
			if p, err := packageOf(doc, opts, ptr); err == nil && p == path && declares(doc, ptr) {
				if n, err := typeName(doc, opts, ptr); err == nil {
					reserved = append(reserved, n)
				}
			}
		}
	}

	p := types.NewPackage(path, name)
	p.SetImports(known)

	parser := importdecl.NewParser(p)
	parser.Reserve(reserved...)

	return parser.ParseAst(nil)
}

// checkLayout reports, for a run with Options.place, a document it cannot
// place, two documents placed in one file and references between the
// documents of two or more packages that form a cycle, which Go forbids
// between the packages.
func checkLayout(doc *jsonschema.Schema, opts Options) error {
	if opts.place == nil {
		return nil
	}

	files := map[string]string{}

	for _, uri := range documentKeys(doc, opts) {
		pl, err := opts.place(doc, uri)
		if err != nil {
			return err
		}

		if prev, ok := files[pl.File]; ok {
			return fmt.Errorf(
				"%w: the documents %s and %s both generate into %s",
				ErrOptions, prev, uri, pl.File,
			)
		}

		files[pl.File] = uri
	}

	return checkImportCycle(doc, opts)
}

// reference is a reference from the schema at From to a schema of another
// package, kept for the message of an import cycle.
type reference struct {
	From, To string
}

// checkImportCycle reports the first cycle of the graph of the packages of
// the documents of doc, an edge leading from the package of a schema
// holding a $ref or a $dynamicRef to the package of its target. Every
// reference counts, whatever Go type it gives, since the validators of a
// reference to raw JSON text import the package of its target too.
func checkImportCycle(doc *jsonschema.Schema, opts Options) error {
	edges := map[string]map[string]reference{}

	for ptr, s := range schemas(doc) {
		if s == nil {
			continue
		}

		for _, kw := range []string{"$ref", "$dynamicRef"} {
			if _, ok := refOf(s, kw); !ok {
				continue
			}

			target, err := refTargetOf(doc, ptr, kw)
			if err != nil {
				continue
			}

			from, err := packageOf(doc, opts, ptr)
			if err != nil {
				return err
			}

			to, err := packageOf(doc, opts, target)
			if err != nil {
				return err
			}

			if from == to {
				continue
			}

			if edges[from] == nil {
				edges[from] = map[string]reference{}
			}

			if _, ok := edges[from][to]; !ok {
				edges[from][to] = reference{From: child(ptr, kw), To: target}
			}
		}
	}

	cycle := findCycle(edges)
	if cycle == nil {
		return nil
	}

	dirs := make([]string, 0, len(cycle))
	refs := make([]string, 0, len(cycle)-1)

	for i, p := range cycle {
		pl, err := placeOfPackage(doc, opts, p)
		if err != nil {
			return err
		}

		dirs = append(dirs, path.Dir(pl.File))

		if i == len(cycle)-1 {
			continue
		}

		r := edges[p][cycle[i+1]]

		from, err := placeOf(doc, opts, ownerDocument(r.From))
		if err != nil {
			return err
		}

		to, err := placeOf(doc, opts, ownerDocument(r.To))
		if err != nil {
			return err
		}

		refs = append(refs, fmt.Sprintf(
			"%s #%s refers to %s", from.Schema, documentPointer(r.From), to.Schema,
		))
	}

	return fmt.Errorf(
		"%w: documents refer to each other in a cycle across the directories %s: %s; "+
			"documents that refer to each other in a cycle must share a directory",
		ErrOptions, strings.Join(dirs, " -> "), strings.Join(refs, ", "),
	)
}

// placeOfPackage returns the placement of a document of the package at
// pkgPath.
func placeOfPackage(doc *jsonschema.Schema, opts Options, pkgPath string) (placement, error) {
	pkgs, err := packagesOf(doc, opts)
	if err != nil {
		return placement{}, err
	}

	for _, pl := range pkgs {
		if pl.Path == pkgPath {
			return pl, nil
		}
	}

	return placement{}, fmt.Errorf("jsonschema: no document of the package %s", pkgPath)
}

// documentPointer returns ptr, a pointer from the root of a layout, as a
// pointer from the root of its document.
func documentPointer(ptr string) string {
	rest, ok := strings.CutPrefix(ptr, "/$defs/")
	if !ok {
		return ptr
	}

	_, after, found := strings.Cut(rest, "/")
	if !found {
		return ""
	}

	return "/" + after
}

// findCycle returns a cycle of the graph of edges, starting and ending at
// one node, or nil. It visits the nodes in sorted order, so that the cycle
// it finds does not depend on the order of the maps.
func findCycle(edges map[string]map[string]reference) []string {
	const (
		visiting = 1
		done     = 2
	)

	state := map[string]int{}

	var stack []string

	var visit func(n string) []string

	visit = func(n string) []string {
		state[n] = visiting
		stack = append(stack, n)

		for _, m := range slices.Sorted(maps.Keys(edges[n])) {
			switch state[m] {
			case visiting:
				i := slices.Index(stack, m)
				return append(slices.Clone(stack[i:]), m)
			case 0:
				if c := visit(m); c != nil {
					return c
				}
			}
		}

		stack = stack[:len(stack)-1]
		state[n] = done

		return nil
	}

	for _, n := range slices.Sorted(maps.Keys(edges)) {
		if state[n] == 0 {
			if c := visit(n); c != nil {
				return c
			}
		}
	}

	return nil
}
