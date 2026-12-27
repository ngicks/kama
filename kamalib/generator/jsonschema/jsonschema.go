package jsonschema

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"iter"
	"path"
	"slices"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/jsonschema"
)

// GeneratorId identifies the generator.
func GeneratorId() base.Id { return base.Id{Namespace: "kama", Name: "jsonschema"} }

// naming names the files the generator writes.
var naming = GeneratorId().Naming()

func init() { base.MustRegister(GeneratorId()) }

// Generator generates the Go types of the schema of an Input.
func Generator() base.Generator[Input] {
	return base.Generator[Input]{Id: GeneratorId(), Generate: Generate}
}

// Input is the input of a run of Generator.
type Input struct {
	// Doc is the schema document.
	Doc     *jsonschema.Schema
	Options Options
}

var (
	// ErrUnsupported reports a keyword or a shape of a schema the generator
	// cannot express in Go, and a name that gives no Go identifier. The
	// error names the JSON pointer of the schema or of the keyword.
	ErrUnsupported = errors.New("jsonschema: unsupported schema")
	// ErrConflict reports two schemas whose Go names collide in one scope.
	ErrConflict = errors.New("jsonschema: name conflict")
	// ErrOptions reports options Generate cannot work with.
	ErrOptions = errors.New("jsonschema: invalid options")
	// ErrUnknownKeyword is the warning of a member of a schema that names no
	// keyword of draft 2020-12, such as a typo or a keyword of an older
	// draft. The warning names its JSON pointer. A member whose name starts
	// with "x-" is an extension keyword and gives none.
	ErrUnknownKeyword = errors.New("jsonschema: unknown keyword")
)

// Options configures Generate.
type Options struct {
	// Package is the name of the package the generated file belongs to.
	Package string
	// TypeName names the Go type of the root schema as it is, so it must be
	// an exported Go identifier. Empty takes the title of the root schema.
	TypeName string
	// Schema is the path of the schema file, followed by # and the JSON
	// pointer of the schema document in the file when the document is a
	// part of it, as a directive names it. The header of the generated file
	// records it as it is, and errors name it.
	Schema string
	// Dir is the directory the generated file lands in. Empty means the
	// directory of the file of Schema.
	Dir string
	// Load returns the document whose retrieval URI is uri, for a reference
	// naming a schema outside the document Generate is given. Generate
	// embeds the documents it loads, as described under References in the
	// package documentation. A nil Load makes such a reference an error.
	Load func(uri string) (*jsonschema.Schema, error)
	// AssertFormats makes the format keyword assert the formats the
	// validator generator has a helper for, as assertedFormats lists.
	// Without it format is an annotation, as draft 2020-12 has it by
	// default.
	AssertFormats bool
	// Validate makes the decoders call Validate of the types the validator
	// generator gives one, as described under Validation in the package
	// documentation.
	Validate bool
	// place places the documents of a layout: Doc is then a root holding
	// nothing but $defs, whose every schema is a document embedded as
	// References describes, keyed by its retrieval URI, and place returns
	// where the declarations of the document of a key go. The root
	// declares no type, and Package and TypeName are not used. Nil makes
	// Doc a document generating into one file.
	place func(doc *jsonschema.Schema, uri string) (placement, error)
	// ExternalTest tells that Package is an external test package, which
	// shares its directory with the package it tests. Its generated files
	// are test files, as in zz_gen.helper.kama_jsonschema_test.go.
	ExternalTest bool
}

// file returns name, the name of a generated file without a directory, as
// the package of o names it: an external test package takes test files.
func (o Options) file(name string) string {
	if !o.ExternalTest || strings.HasSuffix(name, "_test.go") {
		return name
	}

	return strings.TrimSuffix(name, ".go") + "_test.go"
}

// Generate yields the Go declarations of the schema of in, one file
// holding a type for the root schema and for every schema under it that
// needs one. The path of the file is <Package>.kama_jsonschema.go in
// Options.Dir. The helpers the declarations call go to the file
// zz_gen.helper.kama_jsonschema.go of that directory, and the stubs of the
// Validate methods the decoders call, as described under Validation in the
// package documentation, to the file the validator generator writes for
// the file of the declarations.
//
// Generate warns about each unknown keyword of a schema the generator
// reads with an error wrapping ErrUnknownKeyword, in the order of the
// schemas and of the keyword names, then about each validation keyword the
// generated code does not check with an error wrapping ErrUnenforced, in
// the same order. The error it yields wraps ErrUnsupported, ErrConflict or
// ErrOptions, and names Options.Schema unless it is empty.
func Generate(_ context.Context, env base.Env, in Input) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		outs, warnings, err := generate(env, in.Doc, in.Options)
		if err != nil {
			if in.Options.Schema != "" {
				err = fmt.Errorf("jsonschema: %s: %w", in.Options.Schema, err)
			}

			yield(nil, err)

			return
		}

		for _, w := range warnings {
			env.Reporter.Warn(w)
		}

		for _, o := range outs {
			if !yield(o, nil) {
				return
			}
		}
	}
}

// generate returns the files of Generate and the warnings.
func generate(env base.Env, doc *jsonschema.Schema, opts Options) ([]base.Output, []error, error) {
	if opts.place == nil {
		if err := checkPackage(opts.Package); err != nil {
			return nil, nil, err
		}

		if err := checkTypeName(opts.TypeName); err != nil {
			return nil, nil, err
		}
	}

	doc, err := withVocabularies(doc, opts)
	if err != nil {
		return nil, nil, err
	}

	doc, err = bundle(doc, opts)
	if err != nil {
		return nil, nil, err
	}

	if err := checkLayout(doc, opts); err != nil {
		return nil, nil, err
	}

	if err := check(doc, opts); err != nil {
		return nil, nil, err
	}

	var outs []base.Output

	pkgs, err := packagesOf(doc, opts)
	if err != nil {
		return nil, nil, err
	}

	for _, pkg := range pkgs {
		o, err := generatePackageFiles(env, doc, opts, pkg)
		if err != nil {
			return nil, nil, err
		}

		outs = append(outs, o...)
	}

	return outs, slices.Concat(unknownKeywords(doc), unenforcedKeywords(doc, opts)), nil
}

// generatePackageFiles returns the files of the package pkg: a file for
// each document placed in it, holding the declarations of the schemas of
// the document, the file of the helpers they call and the files of the
// stubs of the Validate methods they call.
func generatePackageFiles(
	env base.Env,
	doc *jsonschema.Schema,
	opts Options,
	pkg placement,
) ([]base.Output, error) {
	var (
		outs  []base.Output
		decls []ast.Decl
	)

	for _, uri := range documentsIn(doc, opts, pkg.Path) {
		pl, err := placeOf(doc, opts, uri)
		if err != nil {
			return nil, err
		}

		parts, imports, err := render(doc, opts, uri, pl)
		if err != nil {
			return nil, err
		}

		// A document whose schemas declare no type gives no file.
		if len(parts) == 0 && opts.place != nil {
			continue
		}

		main := base.Composed{
			Path:    pl.File,
			Params:  fileParams(opts, pl),
			Package: pl.Package,
			Imports: imports,
			Parts:   parts,
		}
		outs = append(outs, main)

		_, f, err := parseParts(parts)
		if err != nil {
			return nil, err
		}

		decls = append(decls, f.Decls...)

		stubs, ok, err := stubsFile(env, opts, main)
		if err != nil {
			return nil, err
		}

		if ok {
			outs = append(outs, stubs)
		}
	}

	if len(outs) == 0 {
		return nil, nil
	}

	dir := path.Dir(pkg.File)

	helpers, names, ok, err := helpersFile(opts, dir, pkg, decls)
	if err != nil {
		return nil, err
	}

	if !ok {
		return outs, nil
	}

	helpers.Params = fileParams(opts, pkg)
	if opts.place != nil {
		// The helpers serve the files of every schema file of the package.
		helpers.Params = map[string]any{
			"schema":    opts.Schema,
			"type_name": nil,
			"validate":  opts.Validate,
		}
	}

	if err := checkHelperNames(env.Out, env.Registry, dir, pkg.Package, names); err != nil {
		return nil, err
	}

	return append(outs, helpers), nil
}

// fileParams returns the settings the header of the file of pl records.
func fileParams(opts Options, pl placement) map[string]any {
	typeName := any(nil)
	if opts.TypeName != "" && opts.place == nil {
		typeName = opts.TypeName
	}

	return map[string]any{
		"schema":    pl.Schema,
		"type_name": typeName,
		"validate":  opts.Validate,
	}
}

// unknownKeywords returns a warning for each unknown keyword of the
// schemas of doc.
func unknownKeywords(doc *jsonschema.Schema) []error {
	var warnings []error

	for ptr, s := range schemas(doc) {
		warnings = append(warnings, opiter.MapsSorted(s.Unknown).
			OmitL().
			Filter(func(k string) bool { return !strings.HasPrefix(k, "x-") }).
			Map(func(k string) error { return fmt.Errorf("%w: #%s", ErrUnknownKeyword, child(ptr, k)) }).
			CollectSlice()...)
	}

	return warnings
}

// definesRoot reports whether the root of doc declares the type of a root
// that declares none of its own shape, or of a root that is the nullable
// value of the union it declares, as described under Shapes.
func definesRoot(doc *jsonschema.Schema, opts Options) bool {
	return opts.place == nil && (!declares(doc, "") || nullLifted(doc, ""))
}

// checkTypeName reports name when it is neither empty nor an exported Go
// identifier.
func checkTypeName(name string) error {
	if name != "" && (!token.IsIdentifier(name) || !token.IsExported(name)) {
		return fmt.Errorf("%w: type name %q is no exported Go identifier", ErrOptions, name)
	}

	return nil
}

// checkPackage reports pkg when it is no package name.
func checkPackage(pkg string) error {
	if !token.IsIdentifier(pkg) || pkg == "_" {
		return fmt.Errorf("%w: package name %q", ErrOptions, pkg)
	}

	return nil
}
