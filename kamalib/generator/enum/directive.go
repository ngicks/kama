package enum

import (
	"fmt"
	"go/ast"
	"go/token"
	"iter"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/dircmnt"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// Option keywords of the directive.
const (
	optExport = "export"
	optTagged = "tagged"
	optName   = "name"
	optTag    = "tag"
)

// escapeCall is the call naming a variant the bare form cannot carry.
const escapeCall = "variant"

// directive is the //kama:enum lines of one type spec compiled down. It is
// the one source of the options and the variants of the type: the
// generator reads them nowhere else.
type directive struct {
	export bool
	tagged bool
	// name is the name of the wrapper of a tagged enum, and tag the name of
	// its tag.
	name string
	tag  string
	// variants are in the order of the directive.
	variants []variant
	// pos is the position of the first line.
	pos token.Pos
}

// variant is a variant as the directive writes it.
type variant struct {
	name string
	// value is nil when the directive omits it.
	value expr.Node
	pos   token.Pos
}

// isDirective reports whether c is a //kama:enum line.
func isDirective(c *ast.Comment) bool {
	d, ok := dircmnt.Parse(c.Text)
	return ok && d.ToolName == GeneratorId().Namespace && d.Directive == GeneratorId().Name
}

// lines returns the //kama:enum lines of cg in source order.
func lines(cg *ast.CommentGroup) []*ast.Comment {
	if cg == nil {
		return nil
	}

	return opiter.SlicesValues(cg.List).
		Filter(isDirective).
		CollectSlice()
}

// typeSpecs yields the type specs declared at the top level of f with
// their declarations.
func typeSpecs(f *ast.File) iter.Seq2[*ast.GenDecl, *ast.TypeSpec] {
	return func(yield func(*ast.GenDecl, *ast.TypeSpec) bool) {
		for _, decl := range f.Decls {
			d, ok := decl.(*ast.GenDecl)
			if !ok || d.Tok != token.TYPE {
				continue
			}

			for _, s := range d.Specs {
				if !yield(d, s.(*ast.TypeSpec)) {
					return
				}
			}
		}
	}
}

// docOf returns the doc comment of s, a spec of d: its own, or the doc of
// d when d declares s alone.
func docOf(d *ast.GenDecl, s *ast.TypeSpec) *ast.CommentGroup {
	if s.Doc != nil || len(d.Specs) != 1 {
		return s.Doc
	}

	return d.Doc
}

// misplaced returns an error for each comment group of s holding
// //kama:enum lines that documents no type spec declared at the top level.
func (s source) misplaced() []error {
	owned := map[*ast.CommentGroup]bool{}
	groups := map[*ast.CommentGroup]int{}

	for d, spec := range typeSpecs(s.file) {
		owned[docOf(d, spec)] = true

		if d.Doc != nil && len(d.Specs) > 1 {
			groups[d.Doc] = len(d.Specs)
		}
	}

	var errs []error

	for _, cg := range s.file.Comments {
		ls := lines(cg)
		if len(ls) == 0 || owned[cg] {
			continue
		}

		reason := "the directive documents no type declared at the top level"
		if n := groups[cg]; n > 0 {
			reason = fmt.Sprintf(
				"the directive documents a group of %d types; put it on one type of the group", n,
			)
		}

		errs = append(errs, fmt.Errorf("%w: %s: %s", ErrDirective, s.at(ls[0].Pos()), reason))
	}

	return errs
}

// hasTagged reports whether a directive of s selects the tagged variant.
func (s source) hasTagged() bool {
	for range s.taggedDirectives() {
		return true
	}

	return false
}

// taggedDirectives yields the directives of s that parse and select the
// tagged variant.
func (s source) taggedDirectives() iter.Seq[directive] {
	return opiter.WrapSeq2(s.directives()).
		OmitF().
		Filter(func(dir directive) bool { return dir.tagged }).
		Iter()
}

// directives yields the directives of s that parse, with the type specs
// they document.
func (s source) directives() iter.Seq2[*ast.TypeSpec, directive] {
	return func(yield func(*ast.TypeSpec, directive) bool) {
		for d, spec := range typeSpecs(s.file) {
			ls := lines(docOf(d, spec))
			if len(ls) == 0 {
				continue
			}

			if dir, err := s.parseDirective(ls); err == nil && !yield(spec, dir) {
				return
			}
		}
	}
}

// declaredNames returns the names the declarations of dir, the directive
// documenting spec, declare.
func declaredNames(spec *ast.TypeSpec, dir directive) []string {
	if dir.tagged {
		return taggedNames(dir)
	}

	return constDeclNames(spec.Name.Name, dir)
}

// splitType splits a variant name of a tagged enum, <import path>.<Name>
// or Name, into the path and the name. The path is empty for Name.
func splitType(s string) (pkgPath, name string) {
	// An import path holds dots in its directories, as example.com/m does.
	// The name follows the last dot of the last element.
	last := strings.LastIndex(s, "/") + 1

	pkg, name, ok := strings.CutLast(s[last:], ".")
	if !ok {
		return "", s
	}

	return s[:last] + pkg, name
}
