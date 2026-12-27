package jsonschema

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"iter"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/jsonschema"
	"github.com/ngicks/kama/kamalib/pkg/pathglob"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
)

// ErrNoMatch is the warning of a pattern of schema files that matches no
// file. The warning names the pattern.
var ErrNoMatch = errors.New("jsonschema: pattern matches no file")

// DocumentSet names schema files the proc generates the types of into the
// package of a directory. The paths are slash-separated and relative to the
// root of the out.
type DocumentSet struct {
	// Files are the patterns of the schema files, as package
	// github.com/ngicks/kama/kamalib/pkg/pathglob matches them against the
	// out. A spec may give one pattern as a string.
	Files Globs `json:"files"`
	// OutDir is the directory of the package the types are generated into.
	OutDir string `json:"out_dir"`
	// Package is the name of that package. Empty takes the name the Go files
	// of OutDir declare, or else the base name of OutDir.
	Package string `json:"package"`
	// Uri is the base URI the files are known by: a file of Dir at path p
	// has the retrieval URI Uri followed by p. It ends in /. Empty gives a
	// file the retrieval URI / followed by its path.
	Uri string `json:"uri"`
	// Dir is the directory Uri maps to. Empty takes the longest directory
	// the patterns of Files begin with.
	Dir string `json:"dir"`
	// Unknown captures the keys of a set that name no field.
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys returns the key paths of the keys of a set that name no
// field.
func (d DocumentSet) UnknownKeys() [][]string { return unknownkey.Paths(d.Unknown) }

// Globs are patterns of files. They decode from a JSON array of strings or
// from a string, which is one pattern.
//
// A partial variant would merge the patterns as a list, whereas a set
// replaces them as a whole.
//
//kama:partial ignore
type Globs []string

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (g *Globs) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == '"' {
		var s string
		if err := jsonv2.UnmarshalDecode(dec, &s); err != nil {
			return err
		}

		*g = Globs{s}

		return nil
	}

	var l []string
	if err := jsonv2.UnmarshalDecode(dec, &l); err != nil {
		return err
	}

	*g = l

	return nil
}

// checkDocumentSets reports a set of documents without files or out_dir,
// naming an invalid pattern, path, package or uri, or giving dir without
// uri; two sets of one out_dir naming different packages; and two sets
// mapping one uri to different directories.
func checkDocumentSets(sets []DocumentSet) error {
	for i, d := range sets {
		if err := checkDocumentSet(d); err != nil {
			return fmt.Errorf("%w: documents %d: %w", ErrOptions, i, err)
		}

		for j, prev := range sets[:i] {
			switch {
			case path.Clean(prev.OutDir) == path.Clean(d.OutDir) &&
				prev.Package != "" && d.Package != "" && prev.Package != d.Package:
				return fmt.Errorf(
					"%w: documents %d and %d generate into %s but name packages %q and %q",
					ErrOptions, j, i, path.Clean(d.OutDir), prev.Package, d.Package,
				)
			case setUri(prev) == setUri(d) && setDir(prev) != setDir(d):
				return fmt.Errorf(
					"%w: documents %d and %d map the uri %q to %s and %s",
					ErrOptions, j, i, setUri(d), setDir(prev), setDir(d),
				)
			}
		}
	}

	return nil
}

func checkDocumentSet(d DocumentSet) error {
	if len(d.Files) == 0 {
		return errors.New("no files")
	}

	for _, g := range d.Files {
		if err := pathglob.Check(g); err != nil {
			return err
		}
	}

	switch {
	case d.OutDir == "":
		return errors.New("no out_dir")
	case !fs.ValidPath(path.Clean(d.OutDir)):
		return fmt.Errorf("invalid out_dir %q", d.OutDir)
	case d.Package != "":
		if err := checkPackage(d.Package); err != nil {
			return err
		}
	}

	if d.Uri != "" {
		if _, err := url.Parse(d.Uri); err != nil {
			return fmt.Errorf("invalid uri %q: %w", d.Uri, err)
		}

		if !strings.HasSuffix(d.Uri, "/") {
			return fmt.Errorf("uri %q does not end in /", d.Uri)
		}
	}

	switch {
	case d.Dir == "":
	case d.Uri == "":
		return fmt.Errorf("dir %q without uri", d.Dir)
	case !fs.ValidPath(path.Clean(d.Dir)):
		return fmt.Errorf("invalid dir %q", d.Dir)
	}

	return nil
}

// setDir returns the directory the uri of d maps to: its dir, or else the
// longest directory every pattern of d begins with.
func setDir(d DocumentSet) string {
	if d.Uri != "" && d.Dir != "" {
		return path.Clean(d.Dir)
	}

	dirs := opiter.SlicesValues(d.Files).
		Map(pathglob.Dir).
		CollectSlice()
	if len(dirs) == 0 {
		return "."
	}

	common := strings.Split(dirs[0], "/")

	for _, dir := range dirs[1:] {
		elems := strings.Split(dir, "/")

		n := 0
		for n < len(common) && n < len(elems) && common[n] == elems[n] {
			n++
		}

		common = common[:n]
	}

	if len(common) == 0 {
		return "."
	}

	return path.Join(common...)
}

// setUri returns the base URI of the files of d: its uri, or else / followed
// by setDir of d, so that a file of the out has the retrieval URI / followed
// by its path.
func setUri(d DocumentSet) string {
	if d.Uri != "" {
		return d.Uri
	}

	if dir := setDir(d); dir != "." {
		return "/" + dir + "/"
	}

	return "/"
}

// remotes returns the remotes of p and a remote for each set of its
// documents, mapping the uri of the set to its directory. A reference to a
// file of a set, or to any other file of its directory, then resolves with
// no remotes entry.
func remotes(p ProcParam) []Remote {
	return opiter.SlicesValues(p.Documents).
		Map(func(d DocumentSet) Remote { return Remote{Uri: setUri(d), Dir: setDir(d)} }).
		AppendSeq(slices.Clip(p.Remotes))
}

// matchesAny reports whether a pattern of globs matches file.
func matchesAny(globs []string, file string) bool {
	return slices.ContainsFunc(globs, func(g string) bool {
		return pathglob.Matches(g, file)
	})
}

// relative returns file relative to dir, and whether file lies under dir.
func relative(dir, file string) (string, bool) {
	if dir == "." {
		return file, true
	}

	return strings.CutPrefix(file, dir+"/")
}

// generateDocuments runs Generate on the files the sets of documents of in
// match, as one layout: each file generates into a file of its own in the
// package of the directory its path maps to under the out_dir of its set.
func generateDocuments(
	ctx context.Context,
	env base.Env,
	in procIn,
) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		sets := in.param.Documents

		files, err := documentFiles(env, sets)
		if err != nil {
			yield(nil, err)
			return
		}

		if len(files) == 0 {
			return
		}

		if err := checkLayoutDirs(env, in, files); err != nil {
			yield(nil, err)
			return
		}

		root, err := layoutRoot(
			env.Out,
			files,
			func(file string) string { return fileUri(sets, file) },
		)
		if err != nil {
			yield(nil, err)
			return
		}

		fileOf := func(uri string) (placement, bool, error) {
			for _, f := range files {
				if fileUri(sets, f) == uri {
					pl, err := filePlacement(env, in, f)
					return pl, true, err
				}
			}

			return placement{}, false, nil
		}

		patterns := opiter.SlicesValues(sets).
			FlatMap(func(d DocumentSet) iter.Seq[string] { return slices.Values(d.Files) }).
			CollectSlice()

		for out, err := range Generate(ctx, env, Input{Doc: root, Options: Options{
			Schema:        strings.Join(patterns, " "),
			Load:          remoteLoader(env.Out, remotes(in.param)),
			AssertFormats: in.param.AssertFormats,
			Validate:      in.param.Validate,
			place: layoutPlace(
				fileOf, func(uri string) error { return unmatched(sets, uri) }, sourceFile,
			),
		}}) {
			if !yield(out, err) {
				return
			}
		}
	}
}

// documentFiles returns the files the sets of documents match, sorted,
// warning about each pattern matching none. A file outside the dir of its
// set, or matched by two sets, is an error.
func documentFiles(env base.Env, sets []DocumentSet) ([]string, error) {
	owner := map[string]int{}

	for i, d := range sets {
		for _, g := range d.Files {
			matched, err := pathglob.Match(env.Out, g)
			if err != nil {
				return nil, fmt.Errorf("jsonschema: documents %d: %w", i, err)
			}

			if len(matched) == 0 {
				env.Reporter.Warn(fmt.Errorf("%w: documents %d: %s", ErrNoMatch, i, g))
			}

			for _, f := range matched {
				if j, ok := owner[f]; ok && j != i {
					return nil, fmt.Errorf(
						"%w: documents %d and %d both match %s",
						ErrOptions,
						j,
						i,
						f,
					)
				}

				if _, ok := relative(setDir(d), f); !ok {
					return nil, fmt.Errorf(
						"%w: documents %d: %s lies outside dir %s", ErrOptions, i, f, setDir(d),
					)
				}

				owner[f] = i
			}
		}
	}

	return opiter.MapsSorted(owner).
		OmitL().
		CollectSlice(), nil
}

// setOf returns the set of documents matching file, which documentFiles
// found.
func setOf(sets []DocumentSet, file string) DocumentSet {
	for _, d := range sets {
		if _, inside := relative(setDir(d), file); inside && matchesAny(d.Files, file) {
			return d
		}
	}

	return DocumentSet{}
}

// fileUri returns the retrieval URI of file, which its set of documents
// maps.
func fileUri(sets []DocumentSet, file string) string {
	d := setOf(sets, file)
	rest, _ := relative(setDir(d), file)

	return setUri(d) + rest
}

// fileDir returns the directory the declarations of file go to: the
// directory of file relative to the dir of its set, under the out_dir of
// the set.
func fileDir(sets []DocumentSet, file string) string {
	d := setOf(sets, file)
	rest, _ := relative(setDir(d), file)

	return path.Join(path.Clean(d.OutDir), path.Dir(rest))
}

// filePlacement returns the placement of file, a file the sets of
// documents of in match: the file named after the base name of file in
// the directory fileDir tells.
func filePlacement(env base.Env, in procIn, file string) (placement, error) {
	dir := fileDir(in.param.Documents, file)

	name, err := dirPackage(env.Out, in.param.Documents, dir)
	if err != nil {
		return placement{}, err
	}

	importPath, err := packagePath(env.Out, in, dir)
	if err != nil {
		return placement{}, err
	}

	return placement{
		File:    sourceFile(dir, stem(file)),
		Package: name,
		Path:    importPath,
		Schema:  file,
	}, nil
}

// sourceFile returns the generated file of the declarations of the schema
// file of the base name stem without its extension in dir.
func sourceFile(dir, stem string) string {
	return filepath.ToSlash(naming.SourceFile(path.Join(dir, stem+".go")))
}

// stem returns the base name of the path p without its extension.
func stem(p string) string {
	base := path.Base(p)
	return strings.TrimSuffix(base, path.Ext(base))
}

// unmatched reports uri, the retrieval URI of a document a reference
// loaded, when it names a file under the dir of a set of documents that
// no pattern of the files of the set matches. Generating such a file at
// the place it would take silently would widen a set beyond what it
// names.
func unmatched(sets []DocumentSet, uri string) error {
	for i, d := range sets {
		if rest, ok := strings.CutPrefix(uri, setUri(d)); ok {
			return fmt.Errorf(
				"%w: a document refers to %s, the file %s under the dir %s of documents %d, "+
					"which no pattern of its files matches; widen the files of documents %d",
				ErrOptions, uri, path.Join(setDir(d), rest), setDir(d), i, i,
			)
		}
	}

	return nil
}

// layoutPlace returns the Options.place of a layout. fileOf gives the
// placement of the document of a file the layout matches, and false for
// another document, which a reference loaded. check reports such a
// document the layout must not take. Such a document is placed in the one
// package whose documents refer to it, directly or through other such
// documents, in the file goFile names after the base name of the path of
// its URI in the directory of that package.
func layoutPlace(
	fileOf func(uri string) (placement, bool, error),
	check func(uri string) error,
	goFile func(dir, stem string) string,
) func(doc *jsonschema.Schema, uri string) (placement, error) {
	var place func(doc *jsonschema.Schema, uri string, seen []string) (map[string]placement, error)

	place = func(doc *jsonschema.Schema, uri string, seen []string) (map[string]placement, error) {
		if pl, ok, err := fileOf(uri); ok || err != nil {
			return map[string]placement{pl.Path: pl}, err
		}

		if err := check(uri); err != nil {
			return nil, err
		}

		pkgs := map[string]placement{}

		for _, from := range referrers(doc, uri) {
			if slices.Contains(seen, from) {
				continue
			}

			more, err := place(doc, from, append(seen, uri))
			if err != nil {
				return nil, err
			}

			maps.Copy(pkgs, more)
		}

		return pkgs, nil
	}

	return func(doc *jsonschema.Schema, uri string) (placement, error) {
		pkgs, err := place(doc, uri, nil)
		if err != nil {
			return placement{}, err
		}

		if pl, ok, _ := fileOf(uri); ok {
			return pl, nil
		}

		if len(pkgs) != 1 {
			dirs := opiter.WrapSeq2(opiter.MapsSorted(pkgs)).
				OmitF().
				Map(func(pl placement) string { return path.Dir(pl.File) }).
				CollectSlice()

			return placement{}, fmt.Errorf(
				"%w: the documents of %s refer to %s, which no set of the documents param "+
					"matches; add a set of documents matching its file",
				ErrOptions, listText(dirs), uri,
			)
		}

		var pl placement
		for _, p := range pkgs {
			pl = p
		}

		u, _ := url.Parse(uri)

		return placement{
			File:    goFile(path.Dir(pl.File), stem(u.Path)),
			Package: pl.Package,
			Path:    pl.Path,
			Schema:  uri,
		}, nil
	}
}

// referrers returns the keys of the other documents of doc holding a
// reference to a schema of the document of the key uri, sorted, each once.
func referrers(doc *jsonschema.Schema, uri string) []string {
	var out []string

	for ptr, s := range schemas(doc) {
		from := ownerDocument(ptr)
		if s == nil || from == uri || slices.Contains(out, from) {
			continue
		}

		for _, kw := range []string{"$ref", "$dynamicRef"} {
			if _, ok := refOf(s, kw); !ok {
				continue
			}

			if target, err := refTargetOf(
				doc,
				ptr,
				kw,
			); err == nil &&
				ownerDocument(target) == uri {
				out = append(out, from)
				break
			}
		}
	}

	slices.Sort(out)

	return out
}

// checkLayoutDirs reports a loaded package of in in a directory the files
// generate into that has a schema file, which generates into the
// directory too, and a directory whose package name dirPackage cannot
// give.
func checkLayoutDirs(env base.Env, in procIn, files []string) error {
	dirs := opiter.SlicesValues(files).
		Map(func(f string) string { return fileDir(in.param.Documents, f) }).
		Collect(slices.Sorted)
	dirs = slices.Compact(dirs)

	for _, dir := range dirs {
		if err := checkSchemaFiles(env, in, dir); err != nil {
			return err
		}

		name, err := dirPackage(env.Out, in.param.Documents, dir)
		if err != nil {
			return err
		}

		if !derived(env.Out, in.param.Documents, dir) {
			continue
		}

		for _, other := range dirs {
			if other == dir || path.Dir(other) != path.Dir(dir) {
				continue
			}

			if n, err := dirPackage(env.Out, in.param.Documents, other); err == nil && n == name {
				return fmt.Errorf(
					"%w: the package name %q derived from %s collides with that of %s; "+
						"rename one of the directories",
					ErrOptions, name, dir, other,
				)
			}
		}
	}

	return nil
}

// checkSchemaFiles reports a package of in in dir that has a schema file,
// which generates into dir too.
func checkSchemaFiles(env base.Env, in procIn, dir string) error {
	for _, pkg := range in.pkgs {
		if d, err := base.PackageDir(in.root, pkg); err != nil || d != dir {
			continue
		}

		docs, _, err := schemaFiles.Documents(env.Out, in.root, pkg)
		if err != nil {
			return fmt.Errorf("jsonschema: %w", err)
		}

		if len(docs) > 0 {
			return fmt.Errorf(
				"%w: package %s has the schema file %s, and the documents param generates "+
					"into its directory %s too; generate a package from one of them",
				ErrOptions, pkg.PkgPath, docs[0].Name, dir,
			)
		}
	}

	return nil
}

// layoutRoot returns the root of a layout: the documents of files of fsys,
// each embedded under $defs, keyed by the retrieval URI uriOf gives it, in
// the order of files. The root holds nothing else and declares no type.
func layoutRoot(
	fsys fs.FS,
	files []string,
	uriOf func(file string) string,
) (*jsonschema.Schema, error) {
	root := &jsonschema.Schema{}
	known := map[string]string{}

	for _, f := range files {
		uri := uriOf(f)
		if prev, ok := known[uri]; ok {
			return nil, fmt.Errorf(
				"%w: %s and %s both have the retrieval URI %q", ErrOptions, prev, f, uri,
			)
		}

		known[uri] = f

		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, fmt.Errorf("jsonschema: %w", err)
		}

		// The document is decoded from the raw bytes, as a schema file of a
		// package is.
		var doc jsonschema.Schema
		if err := jsonv2.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("jsonschema: %s: %w", f, err)
		}

		if doc.Bool.IsSome() {
			return nil, fmt.Errorf(
				"%w: %s is a boolean schema, which declares no type", ErrUnsupported, f,
			)
		}

		e, err := embedded(&doc, uri)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrUnsupported, f, err)
		}

		root.Defs = append(root.Defs, jsonschema.NamedSchema{Name: uri, Schema: e})
	}

	return root, nil
}

// dirPackage returns the name of the package of dir of fsys that the files
// of the sets of documents generate into. The Go files of dir written by
// hand decide it. Otherwise an out_dir of a set takes the package of the
// set, or else its base name, and another directory takes its base name
// when that is a package name, or else the name derivedName gives.
func dirPackage(fsys fs.FS, sets []DocumentSet, dir string) (string, error) {
	declared, err := declaredPackages(fsys, dir)
	if err != nil {
		return "", err
	}

	name, isOut := "", false

	for _, d := range sets {
		if path.Clean(d.OutDir) == dir {
			name, isOut = cmp.Or(name, d.Package), true
		}
	}

	switch {
	case len(declared) > 1:
		return "", fmt.Errorf(
			"%w: the Go files of %s declare the packages %s", ErrOptions, dir, listText(declared),
		)
	case len(declared) == 1 && name != "" && name != declared[0]:
		return "", fmt.Errorf(
			"%w: documents name the package %q for %s, whose Go files declare the package %q",
			ErrOptions, name, dir, declared[0],
		)
	case len(declared) == 1:
		return declared[0], nil
	case name != "":
		return name, nil
	case checkPackage(path.Base(dir)) == nil:
		return path.Base(dir), nil
	case isOut:
		return "", fmt.Errorf(
			"%w: the base name of %s is no package name; set package", ErrOptions, dir,
		)
	}

	return derivedName(dir)
}

// derived reports whether the package of dir takes the name derivedName
// gives.
func derived(fsys fs.FS, sets []DocumentSet, dir string) bool {
	declared, err := declaredPackages(fsys, dir)
	if err != nil || len(declared) > 0 || checkPackage(path.Base(dir)) == nil {
		return false
	}

	return !slices.ContainsFunc(
		sets,
		func(d DocumentSet) bool { return path.Clean(d.OutDir) == dir },
	)
}

// derivedName returns the base name of dir without the characters an
// identifier cannot hold, as my-types gives mytypes and v1.2 gives v12. A
// result that is empty, starts with a digit or is a keyword is an error.
func derivedName(dir string) (string, error) {
	name := strings.Map(func(r rune) rune {
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}

		return -1
	}, path.Base(dir))

	if err := checkPackage(name); err != nil {
		return "", fmt.Errorf(
			"%w: %s gives no package name; rename the directory", ErrOptions, dir,
		)
	}

	return name, nil
}

// declaredPackages returns the names of the packages the Go files of dir
// of fsys written by hand declare, each once. Test files and generated
// files, as ast.IsGenerated tells, do not count, so that a package the
// proc created takes a changed name on the next run.
func declaredPackages(fsys fs.FS, dir string) ([]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("jsonschema: %w", err)
	}

	var declared []string

	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".go" || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}

		file := path.Join(dir, e.Name())

		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, fmt.Errorf("jsonschema: %w", err)
		}

		f, err := parser.ParseFile(
			token.NewFileSet(), file, src, parser.PackageClauseOnly|parser.ParseComments,
		)
		if err != nil {
			return nil, fmt.Errorf("jsonschema: %w", err)
		}

		if !ast.IsGenerated(f) && !slices.Contains(declared, f.Name.Name) {
			declared = append(declared, f.Name.Name)
		}
	}

	return declared, nil
}

// packagePath returns the import path of the package of dir: the path of
// the module holding dir joined with the path of dir in the module. The
// module of a loaded package of in whose directory is the nearest one
// above dir holds it, or else the go.mod of fsys nearest above dir.
func packagePath(fsys fs.FS, in procIn, dir string) (string, error) {
	abs := filepath.Join(in.root, filepath.FromSlash(dir))

	var mod *packages.Module

	packages.Visit(in.pkgs, nil, func(p *packages.Package) {
		m := p.Module
		if m == nil || m.Dir == "" || mod != nil && len(m.Dir) <= len(mod.Dir) {
			return
		}

		if rel, err := filepath.Rel(m.Dir, abs); err == nil && filepath.IsLocal(rel) {
			mod = m
		}
	})

	if mod != nil {
		rel, _ := filepath.Rel(mod.Dir, abs)
		return path.Join(mod.Path, filepath.ToSlash(rel)), nil
	}

	for d := dir; ; d = path.Dir(d) {
		src, err := fs.ReadFile(fsys, path.Join(d, "go.mod"))
		if err == nil {
			if m := modulePath(src); m != "" && d == dir {
				return m, nil
			} else if m != "" {
				rel, _ := relative(d, dir)
				return path.Join(m, rel), nil
			}
		}

		if d == "." {
			break
		}
	}

	return "", fmt.Errorf(
		"%w: no module holds %s: no loaded package lies in a module above it, and no go.mod "+
			"lies above it in the out",
		ErrOptions, dir,
	)
}

// modulePath returns the path the module directive of the go.mod src
// declares, or "".
func modulePath(src []byte) string {
	for line := range strings.Lines(string(src)) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module")
		if !ok || rest == "" || rest[0] != ' ' && rest[0] != '\t' {
			continue
		}

		rest, _, _ = strings.Cut(strings.TrimSpace(rest), "//")
		rest = strings.TrimSpace(rest)

		if p, err := strconv.Unquote(rest); err == nil {
			return p
		}

		return rest
	}

	return ""
}
