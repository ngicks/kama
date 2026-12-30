package enum

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"iter"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
)

// GeneratorId identifies the generator.
func GeneratorId() base.Id { return base.Id{Namespace: "kama", Name: "enum"} }

func init() { base.MustRegister(GeneratorId()) }

// Generator edits the files of the packages of an Input.
func Generator() base.Generator[Input] {
	return base.Generator[Input]{Id: GeneratorId(), Generate: Generate}
}

var (
	// ErrDirective is wrapped by the errors about a directive that does not
	// parse, holds an item that is repeated or unknown, or stands where no
	// enum can be generated.
	ErrDirective = errors.New("enum: invalid directive")
	// ErrConst is wrapped by the errors about a const enum whose type or
	// values do not fit.
	ErrConst = errors.New("enum: invalid const enum")
	// ErrTagged is wrapped by the errors about a tagged enum whose interface
	// or variants do not fit.
	ErrTagged = errors.New("enum: invalid tagged enum")
	// ErrExport is wrapped by the warning about the option export on a type
	// name whose first letter has no upper case.
	ErrExport = errors.New("enum: cannot export")
)

// Input is the input of a run of Generator.
type Input struct {
	// Pkgs are the packages whose files the run edits, as
	// base.SourcePackages picks them.
	Pkgs []*packages.Package
	// Root is the absolute directory of the root of the output. A file
	// outside it is not read.
	Root string
	// SkipFormat sets base.Whole.SkipFormat on each file the run edits.
	SkipFormat bool
}

// Scope returns the scope of the stale check of a run on in: the files of
// Pkgs under Root.
func (in Input) Scope() base.Scope {
	files := opiter.SlicesValues(in.Pkgs).
		FlatMap(func(pkg *packages.Package) iter.Seq[string] { return slices.Values(in.files(pkg)) }).
		CollectSlice()

	return base.Scope{Files: files}
}

// naming names the shared file of a package.
var naming = GeneratorId().Naming()

// helperKind is the kind of the shared file holding the functions the
// methods of tagged enums call.
const helperKind = "helper"

// Generate edits every file of in holding a directive or a declaration
// carrying the mark of the generator, and yields each such file as a
// base.Whole. It yields the shared file of each package holding a tagged
// enum as a base.Composed. The package doc tells the rules.
func Generate(_ context.Context, env base.Env, in Input) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		if err := base.CheckPackages(
			GeneratorId(),
			in.Pkgs,
			env.AllowTypeErrors,
			env.Reporter.Warn,
		); err != nil {
			yield(nil, err)
			return
		}

		for _, pkg := range in.packages() {
			// helperDir is the directory of the shared file of pkg, empty while
			// no file of pkg holds a tagged enum.
			helperDir := ""

			for _, rel := range in.files(pkg) {
				s, err := readSource(env.Out, pkg, rel)
				if err != nil {
					if !yield(nil, err) {
						return
					}

					continue
				}

				// A file of another generator, such as one copying doc comments,
				// is rewritten by that generator, which would drop the edits.
				if ast.IsGenerated(s.file) || !s.touched(env) {
					continue
				}

				if s.hasTagged() {
					helperDir = path.Dir(rel)
				}

				for out, err := range s.edit(env, in) {
					if !yield(out, err) {
						return
					}
				}
			}

			if helperDir != "" && !yield(helperFile(pkg, helperDir)) {
				return
			}
		}
	}
}

// packages returns the packages of in ordered by path.
func (in Input) packages() []*packages.Package {
	return slices.SortedFunc(slices.Values(in.Pkgs), func(a, b *packages.Package) int {
		return cmp.Compare(a.PkgPath, b.PkgPath)
	})
}

// files returns the files of pkg under the root of in as sorted paths of
// the output.
func (in Input) files(pkg *packages.Package) []string {
	return opiter.SlicesValues(pkg.Syntax).
		Map(func(f *ast.File) string { return pkg.Fset.Position(f.FileStart).Filename }).
		Disassemble(func(abs string) (string, bool) { return relPath(in.Root, abs) }).
		Filter(func(_ string, ok bool) bool { return ok }).
		OmitL().
		Collect(slices.Sorted)
}

// relPath returns abs as a path of the output under root.
func relPath(root, abs string) (string, bool) {
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// source is a file of a package as the output holds it. The content may
// differ from what the package was loaded from, so positions come from
// this parse, and the types come from the package by name.
type source struct {
	pkg  *packages.Package
	rel  string
	src  []byte
	fset *token.FileSet
	file *ast.File
}

func readSource(fsys fs.FS, pkg *packages.Package, rel string) (source, error) {
	src, err := fs.ReadFile(fsys, rel)
	if err != nil {
		return source{}, fmt.Errorf("enum: read %q: %w", rel, err)
	}

	fset := token.NewFileSet()

	f, err := parser.ParseFile(fset, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return source{}, fmt.Errorf("enum: parse %q: %w", rel, err)
	}

	return source{pkg: pkg, rel: rel, src: src, fset: fset, file: f}, nil
}

// at spells p for messages, as file:line:column.
func (s source) at(p token.Pos) string {
	pos := s.fset.Position(p)
	return fmt.Sprintf("%s:%d:%d", s.rel, pos.Line, pos.Column)
}

// offset returns the byte offset of p in src.
func (s source) offset(p token.Pos) int { return s.fset.Position(p).Offset }
