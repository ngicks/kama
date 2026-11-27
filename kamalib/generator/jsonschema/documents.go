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
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/generator/utils/base"
	"github.com/ngicks/kama/kamalib/pkg/jsonschema"
	"github.com/ngicks/kama/kamalib/pkg/pathglob"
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

// outDirs returns the out_dir of each set, cleaned, each once and sorted.
func outDirs(sets []DocumentSet) []string {
	dirs := opiter.SlicesValues(sets).
		Map(func(d DocumentSet) string { return path.Clean(d.OutDir) }).
		Collect(slices.Sorted)

	return slices.Compact(dirs)
}

// generateDocumentSets runs Generate on the files of the sets of documents
// of in whose out_dir is dir, generating them into one file of the package
// of dir as one collection of documents.
func generateDocumentSets(
	ctx context.Context,
	env base.Env,
	in procIn,
	dir string,
) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		files, err := setFiles(env, in.param.Documents, dir)
		if err != nil {
			yield(nil, err)
			return
		}

		if len(files) == 0 {
			return
		}

		if err := checkSchemaFiles(env, in, dir); err != nil {
			yield(nil, err)
			return
		}

		var (
			name     string
			patterns []string
		)

		for _, d := range in.param.Documents {
			if path.Clean(d.OutDir) == dir {
				name = cmp.Or(name, d.Package)
				patterns = append(patterns, d.Files...)
			}
		}

		pkg, err := targetPackage(env.Out, dir, name)
		if err != nil {
			yield(nil, err)
			return
		}

		uriOf := func(file string) string { return fileUri(in.param.Documents, dir, file) }

		root, err := collection(env.Out, files, uriOf)
		if err != nil {
			yield(nil, err)
			return
		}

		for out, err := range Generate(ctx, env, Input{Doc: root, Options: Options{
			Package:       pkg,
			Schema:        strings.Join(patterns, " "),
			Dir:           dir,
			Load:          remoteLoader(env.Out, remotes(in.param)),
			AssertFormats: in.param.AssertFormats,
			Validate:      in.param.Validate,
			Collection:    true,
		}}) {
			if !yield(out, err) {
				return
			}
		}
	}
}

// setFiles returns the files the sets of documents of out_dir dir match,
// sorted, warning about each pattern matching none. A file of no Dir of
// its set, or matched by two sets, is an error.
func setFiles(env base.Env, sets []DocumentSet, dir string) ([]string, error) {
	owner := map[string]int{}

	for i, d := range sets {
		if path.Clean(d.OutDir) != dir {
			continue
		}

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
						"%w: documents %d and %d both match %s and generate into %s",
						ErrOptions, j, i, f, dir,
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

// fileUri returns the retrieval URI of file, which the set of documents of
// out_dir dir matching it maps.
func fileUri(sets []DocumentSet, dir, file string) string {
	for _, d := range sets {
		if path.Clean(d.OutDir) != dir || !matchesAny(d.Files, file) {
			continue
		}

		rest, _ := relative(setDir(d), file)

		return setUri(d) + rest
	}

	return "/" + file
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

// collection returns the collection of documents of files of fsys, each
// embedded under $defs of the root, keyed by the retrieval URI uriOf gives
// it, in the order of files.
func collection(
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
				"%w: %s and %s both have the retrieval URI %q",
				ErrOptions,
				prev,
				f,
				uri,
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

// targetPackage returns the name of the package of dir of fsys that a
// collection generates into: the name the Go files of dir written by hand
// declare, which name must equal when it is set, or else name, or else the
// base name of dir. Test files and generated files, as ast.IsGenerated
// tells, do not count, so that a package the proc created takes a changed
// name on the next run.
func targetPackage(fsys fs.FS, dir, name string) (string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("jsonschema: %w", err)
	}

	var declared []string

	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".go" || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}

		file := path.Join(dir, e.Name())

		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return "", fmt.Errorf("jsonschema: %w", err)
		}

		f, err := parser.ParseFile(
			token.NewFileSet(), file, src, parser.PackageClauseOnly|parser.ParseComments,
		)
		if err != nil {
			return "", fmt.Errorf("jsonschema: %w", err)
		}

		if !ast.IsGenerated(f) && !slices.Contains(declared, f.Name.Name) {
			declared = append(declared, f.Name.Name)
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
	}

	if err := checkPackage(path.Base(dir)); err != nil {
		return "", fmt.Errorf(
			"%w: the base name of %s is no package name; set package", ErrOptions, dir,
		)
	}

	return path.Base(dir), nil
}
