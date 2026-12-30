// Package filescope spells packages and types in a generated Go file whose
// declarations a generator builds as dst nodes. It is a helper a generator
// may import beside the framework of package base.
package filescope

import (
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"

	"github.com/dave/dst"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/gofragment/dstfragment"
	"github.com/ngicks/kama/kamalib/pkg/importdecl"
	"github.com/ngicks/kama/kamalib/pkg/typeprint/dsttype"
)

// Scope is what a generator spells packages and types through in one
// generated file: the package the file belongs to and the imports of the
// file.
//
// The imports start empty. Spelling a package or a type records the
// package as used. A [base.Composed] holding Imports declares the packages
// used.
type Scope struct {
	// Pkg is the package the file belongs to.
	Pkg *packages.Package
	// Imports are the imports of the file.
	Imports *importdecl.Map

	parser *importdecl.Parser
}

// New returns the scope of a new file of pkg.
//
// An import name avoids the predeclared identifiers, the package-level
// identifiers of pkg and reserve, which are the identifiers the generated
// declarations declare themselves: an import of such a name would shadow,
// or be shadowed by, what the declarations spell.
//
// require are the paths of packages the file spells by path rather than
// through a type of pkg. A package pkg does not import, directly or not,
// is unknown otherwise. Such a package takes its name from known, the
// other packages the caller loaded, else the last element of its path.
func New(
	pkg *packages.Package,
	reserve, require []string,
	known ...*types.Package,
) (*Scope, error) {
	parser := importdecl.NewParser(pkg.Types)
	parser.Reserve(types.Universe.Names()...)
	parser.Reserve(pkg.Types.Scope().Names()...)
	parser.Reserve(reserve...)

	for _, path := range require {
		name := filepath.Base(path)

		for _, k := range known {
			if k.Path() == path {
				name = k.Name()
			}
		}

		err := parser.Require(importdecl.Import{
			Package: importdecl.Package{Path: path, Name: name},
		})
		if err != nil {
			return nil, err
		}
	}

	s := &Scope{Pkg: pkg, parser: parser}

	return s.Fresh()
}

// Fresh returns a scope of another file of the same package with the same
// reserved identifiers and required packages, and with no package used.
func (s *Scope) Fresh() (*Scope, error) {
	m, err := s.parser.ParseAst(nil)
	if err != nil {
		return nil, err
	}

	return &Scope{Pkg: s.Pkg, Imports: m, parser: s.parser}, nil
}

// Ident returns the identifier the file refers to the package at path by,
// and records the package as used. It reports false for a package the
// scope does not know.
func (s *Scope) Ident(path string) (string, bool) { return s.Imports.Ident(path) }

// TypeExpr spells t as a type expression of the file.
func (s *Scope) TypeExpr(t types.Type) (dst.Expr, error) {
	return dsttype.Dst(t, s.Imports, s.Pkg.PkgPath)
}

// TypeString spells t as the source text of a type expression of the file.
func (s *Scope) TypeString(t types.Type) (string, error) {
	e, err := s.TypeExpr(t)
	if err != nil {
		return "", err
	}

	b, err := dstfragment.PrintDstExpr(e)
	if err != nil {
		return "", fmt.Errorf("filescope: %w", err)
	}

	return string(b), nil
}

// Position returns the position of pos in the files of the package.
func (s *Scope) Position(pos token.Pos) token.Position { return s.Pkg.Fset.Position(pos) }

// FuncContext returns a context positioned at a new root scope for one
// generated function, which spells the type parameters tparams. The scope
// avoids the predeclared identifiers and the package-level identifiers of
// the package, both of which the function may spell, and the identifiers
// of the imports of the file.
func (s *Scope) FuncContext(tparams []string) genhelper.BaseContext {
	sc := genhelper.NewScope()
	sc.ReserveUniverse()
	sc.ReserveTypes(s.Pkg.Types.Scope())
	sc.Reserve(tparams...)

	return genhelper.NewBaseContext(sc, &genhelper.Package{Imports: s.Imports, Path: s.Pkg.PkgPath})
}

// Parts prints each of decls as a [base.Decl] of its own, so that the
// framework marks each declaration.
func Parts(decls []dst.Decl) ([]base.Part, error) {
	parts := make([]base.Part, 0, len(decls))

	for _, d := range decls {
		b, err := dstfragment.PrintDstDecls([]dst.Decl{d})
		if err != nil {
			return nil, fmt.Errorf("filescope: %w", err)
		}

		parts = append(parts, base.Decl(b))
	}

	return parts, nil
}

// ParseParts parses src, holding top-level declarations only, and returns
// them as [Parts] does.
func ParseParts(src []byte) ([]base.Part, error) {
	decls, err := dstfragment.ParseDstDecls(src)
	if err != nil {
		return nil, fmt.Errorf("filescope: %w", err)
	}

	return Parts(decls)
}
