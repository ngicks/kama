package enum

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/importdecl"
)

// edit replaces src[start:end] with text. An insertion has start == end.
type edit struct {
	start, end int
	text       string
}

// touched reports whether s holds a directive or a declaration carrying
// the mark of the generator.
func (s source) touched(env base.Env) bool {
	hasLines := opiter.SlicesValues(s.file.Comments).
		Any(func(cg *ast.CommentGroup) bool { return len(lines(cg)) > 0 })

	return hasLines || opiter.SlicesValues(s.file.Decls).
		Any(func(d ast.Decl) bool { return marked(env, d) })
}

// marked reports whether a doc comment of d carries the mark of the
// generator.
func marked(env base.Env, d ast.Decl) bool {
	return slices.ContainsFunc(base.AstDeclDocs(d), func(cg *ast.CommentGroup) bool {
		gen, ok := env.Registry.Generated(cg)
		return ok && gen == GeneratorId().String()
	})
}

// edit yields s with the marked declarations stripped and the
// declarations of its directives inserted, or the errors of its
// directives.
//
// A declaration goes in as an empty line and its text at the end of the
// line ending the type declaration. A marked declaration goes out with the
// white space before it back to the end of the text before it. So a strip
// undoes an insertion, and a run on its own output changes nothing.
func (s source) edit(env base.Env, in Input) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		errs := s.misplaced()

		m, err := s.imports(in)
		if err != nil {
			yield(nil, err)
			return
		}

		c := s.genContext(m)

		edits := opiter.SlicesValues(s.file.Decls).
			Filter(func(d ast.Decl) bool { return marked(env, d) }).
			Map(s.strip).
			CollectSlice()

		for d, spec := range typeSpecs(s.file) {
			ls := lines(docOf(d, spec))
			if len(ls) == 0 {
				continue
			}

			text, err := s.generate(env, in, c, spec, ls)
			if err != nil {
				errs = append(errs, err)
				continue
			}

			at := s.lineEnd(d.End())
			edits = append(edits, edit{start: at, end: at, text: "\n\n" + text})
		}

		if len(errs) > 0 {
			for _, err := range errs {
				if !yield(nil, err) {
					return
				}
			}

			return
		}

		edits = append(edits, s.importEdits(m)...)

		yield(base.Whole{Path: s.rel, Content: apply(s.src, edits), SkipFormat: in.SkipFormat}, nil)
	}
}

// generate returns the declarations of the directive ls documenting spec,
// rendered in c.
func (s source) generate(
	env base.Env,
	in Input,
	c genCtx,
	spec *ast.TypeSpec,
	ls []*ast.Comment,
) (string, error) {
	dir, err := s.parseDirective(ls)
	if err != nil {
		return "", err
	}

	switch {
	case spec.Assign.IsValid():
		return "", fmt.Errorf(
			"%w: %s: %s is an alias; put the directive on a defined type",
			ErrDirective, s.at(dir.pos), spec.Name.Name,
		)
	case spec.TypeParams != nil:
		return "", fmt.Errorf(
			"%w: %s: %s is generic; put the directive on a type without type parameters",
			ErrDirective, s.at(dir.pos), spec.Name.Name,
		)
	case dir.tagged:
		return s.taggedDecls(env, in, c, spec, dir)
	}

	return s.constDecls(env, c, spec, dir)
}

// strip returns the edit removing d, a marked declaration, with its doc
// comment, the rest of its last line and the white space before it.
func (s source) strip(d ast.Decl) edit {
	start := d.Pos()
	if docs := base.AstDeclDocs(d); docs[0] != nil {
		start = docs[0].Pos()
	}

	from := s.offset(start)
	for from > 0 && isSpace(s.src[from-1]) {
		from--
	}

	return edit{start: from, end: s.lineEnd(d.End())}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// lineEnd returns the offset of the newline ending the line of p, or the
// length of the file.
func (s source) lineEnd(p token.Pos) int {
	off := s.offset(p)
	if i := bytes.IndexByte(s.src[off:], '\n'); i >= 0 {
		return off + i
	}

	return len(s.src)
}

// apply returns src with edits applied. Edits do not overlap. An insertion
// at the start of a removal goes before it, and insertions at one offset
// keep their order.
func apply(src []byte, edits []edit) []byte {
	sorted := slices.SortedStableFunc(slices.Values(edits), func(a, b edit) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end))
	})

	var b bytes.Buffer

	last := 0

	for _, e := range sorted {
		b.Write(src[last:e.start])
		b.WriteString(e.text)
		last = e.end
	}

	b.Write(src[last:])

	return b.Bytes()
}

// Import paths the declarations of a tagged enum use.
const (
	jsonPath      = "encoding/json/v2"
	jsontextPath  = "encoding/json/jsontext"
	xmlPath       = "encoding/xml"
	validatorPath = "github.com/ngicks/kama/kamaruntime/validator"
)

// taggedImports are the imports of the declarations of a tagged enum. The
// names are given since a first run may load none of the packages.
var taggedImports = []importdecl.Import{
	{Package: importdecl.Package{Path: jsonPath, Name: "json"}},
	{Package: importdecl.Package{Path: jsontextPath, Name: "jsontext"}},
	{Package: importdecl.Package{Path: xmlPath, Name: "xml"}},
	{Package: importdecl.Package{Path: validatorPath, Name: "validator"}},
}

// imports returns the import map of s. A file holding a tagged enum
// requires taggedImports. The names of the package and those the
// directives of s declare are reserved, so that an import added to s
// takes none of them.
func (s source) imports(in Input) (*importdecl.Map, error) {
	p := importdecl.NewParserFromPackages(in.Pkgs)

	if s.hasTagged() {
		if err := p.Require(taggedImports...); err != nil {
			return nil, fmt.Errorf("enum: %s: %w", s.rel, err)
		}
	}

	if s.pkg.Types != nil {
		p.Reserve(s.pkg.Types.Scope().Names()...)
	}

	for dir := range s.taggedDirectives() {
		p.Reserve(taggedNames(dir)...)
	}

	m, err := p.ParseAst(s.file.Imports)
	if err != nil {
		return nil, fmt.Errorf("enum: %s: %w", s.rel, err)
	}

	return m, nil
}

// importEdits returns the edits adding the imports m misses to s: into the
// last parenthesized import declaration, else in a new declaration after
// the last import declaration or the package clause.
func (s source) importEdits(m *importdecl.Map) []edit {
	specs := strings.Join(
		opiter.WrapSeq(m.Missing()).
			Map(func(imp importdecl.Import) string { return "\n\t" + importSpec(imp) }).
			CollectSlice(),
		"",
	)

	if specs == "" {
		return nil
	}

	found, _ := opiter.SlicesValues(s.file.Decls).
		Filter(func(d ast.Decl) bool {
			g, ok := d.(*ast.GenDecl)
			return ok && g.Tok == token.IMPORT
		}).
		Last().
		Unpack()

	last, _ := found.(*ast.GenDecl)

	if last == nil || !last.Lparen.IsValid() {
		after := s.file.Name.End()
		if last != nil {
			after = last.End()
		}

		at := s.lineEnd(after)

		return []edit{{start: at, end: at, text: "\n\nimport (" + specs + "\n)"}}
	}

	// A spec sharing the line of the closing parenthesis ends before it.
	rparen := s.offset(last.Rparen)
	at := rparen

	if len(last.Specs) > 0 {
		at = min(rparen, s.lineEnd(last.Specs[len(last.Specs)-1].End()))
	}

	if at == rparen {
		specs += "\n"
	}

	return []edit{{start: at, end: at, text: specs}}
}

func importSpec(imp importdecl.Import) string {
	if imp.Name != "" {
		return imp.Name + " " + strconv.Quote(imp.Package.Path)
	}

	return strconv.Quote(imp.Package.Path)
}
