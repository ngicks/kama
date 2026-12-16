package enum

import (
	"go/ast"
	"go/types"
	"iter"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/importdecl"
)

type (
	genCtx  = genhelper.BaseContext
	genStep = genhelper.Step[genCtx]
	genExpr = genhelper.Gen[genCtx]
	genCase = genhelper.Case[genCtx]
)

// lang is the vocabulary of steps of the generated declarations.
var lang genhelper.Lang[genCtx]

// emptyLine is an empty line between statements, as wsl asks for.
var emptyLine = lang.Stmt("")

// renderTagged returns the declarations of dir, a tagged enum on spec that
// taggedDecls checked, rendered in c. Each declaration carries the mark.
func (s source) renderTagged(
	in Input,
	c genCtx,
	spec *ast.TypeSpec,
	dir directive,
) (string, error) {
	r := renderer{s: s, in: in, spec: spec, dir: dir}

	return renderDecls(
		c,
		r.wrapper(),
		r.constructor(),
		r.value(),
		r.unknown(),
		r.unknownMethod(),
		r.validate(),
		r.marshalJson(),
		r.unmarshalJson(),
		r.marshalXml(),
		r.unmarshalXml(),
	)
}

// renderer renders the declarations of one tagged enum. It holds the
// source they derive from, and nothing derived from it.
type renderer struct {
	s    source
	in   Input
	spec *ast.TypeSpec
	dir  directive
}

// genContext returns the context the declarations of s render in, with
// the import map m of s.
//
// NewBaseContext links the scope with m, so that a local of a generated
// function takes no identifier of an import. The scope holds the
// predeclared names, the names of the package and those the directives of
// s declare, which a first run has not declared yet. A local taking one of
// them would shadow what a function refers to, and would change its name
// on the next run. The functions also call the shared kamaEnum functions,
// which no role of a local starts like.
func (s source) genContext(m *importdecl.Map) genCtx {
	sc := genhelper.NewScope()
	sc.ReserveUniverse()

	if s.pkg.Types != nil {
		sc.ReserveTypes(s.pkg.Types.Scope())
	}

	for spec, dir := range s.directives() {
		sc.Reserve(declaredNames(spec, dir)...)
	}

	return genhelper.NewBaseContext(sc, &genhelper.Package{Imports: m, Path: s.pkg.PkgPath})
}

// renderDecls renders decls in c, separated by empty lines, without the
// trailing newline.
//
// The text stays as genhelper renders it. The formatter of the output, or
// the formatter of the project when the run skips that one, formats it.
func renderDecls(c genCtx, decls ...genStep) (string, error) {
	texts, err := opiter.TryCollect(
		opiter.SlicesValues(decls).
			Disassemble(func(d genStep) (string, error) { return lang.Render(c, d) }),
	)
	if err != nil {
		return "", err
	}

	return strings.TrimSuffix(strings.Join(texts, "\n"), "\n"), nil
}

// doc returns the doc comment of a generated declaration: the text format
// and args render, wrapped at commentWidth, and the mark.
func doc(format string, args ...any) genExpr {
	text := lang.Expr(format, args...)

	return lang.Comment(
		func(c genCtx) (string, error) {
			s, err := text(c)
			return genhelper.WrapComment(s, commentWidth), err
		},
		lang.Expr(""),
		lang.Expr("%s", GeneratorId().Marker()),
	)
}

// commentWidth is the width a doc comment wraps at, its "// " included.
// golines rewraps a comment longer than its limit, 100, which a run would
// undo.
const commentWidth = 80

// qual spells name of the package at pkgPath, recording its import as
// missing where the file lacks it.
func qual(pkgPath, name string) genExpr {
	return func(c genCtx) (string, error) { return c.Package().Qual(pkgPath, name) }
}

// typ spells t as the file spells it, recording the import of a type of
// another package as missing where the file lacks it.
func typ(t types.Type) genExpr {
	return func(c genCtx) (string, error) { return c.Package().Type(t) }
}

func (r renderer) wrapper() genStep {
	return lang.Steps(
		lang.Line(doc(
			"%s holds one variant of %s. Its JSON and XML forms carry the tag %q.",
			r.dir.name, r.spec.Name.Name, r.dir.tag,
		)),
		lang.Stmt("type %s struct {", r.dir.name),
		lang.Stmt("value %s", r.ifaceType()),
		lang.Stmt("}"),
	)
}

func (r renderer) constructor() genStep {
	return lang.DocFunc(
		doc(
			"%s returns a %s holding %s.",
			constructorName(r.dir), r.dir.name, genhelper.Ref("v"),
		),
		lang.Expr(
			"func %s(%s %s) %s",
			constructorName(r.dir), genhelper.Decl("v"), r.ifaceType(), r.dir.name,
		),
		lang.Stmt("return %s{value: %s}", r.dir.name, genhelper.Ref("v")),
	)
}

func (r renderer) value() genStep {
	return lang.DocFunc(
		doc("Value returns the variant %s holds, or nil.", genhelper.Ref("v")),
		lang.Expr("func (%s %s) Value() %s", genhelper.Decl("v"), r.dir.name, r.ifaceType()),
		lang.Stmt("return %s.value", genhelper.Ref("v")),
	)
}

func (r renderer) unknown() genStep {
	return lang.Steps(
		lang.Line(doc(
			"%s is a %s whose tag is missing or names no variant. Tag is the tag read, "+
				"HasTag tells whether it was present, and Json is the JSON value read.",
			unknownName(r.dir), r.dir.name,
		)),
		lang.Stmt("type %s struct {", unknownName(r.dir)),
		lang.Stmt("Tag string"),
		lang.Stmt("HasTag bool"),
		lang.Stmt("Json %s", qual(jsontextPath, "Value")),
		lang.Stmt("err error"),
		lang.Stmt("}"),
	)
}

func (r renderer) unknownMethod() genStep {
	method, _ := ifaceMethod(r.spec)
	name := method.Names[0].Name

	return lang.Steps(
		lang.Line(doc(
			"%s makes %s a %s. It does nothing.", name, unknownName(r.dir), r.spec.Name.Name,
		)),
		lang.Stmt("func (%s) %s(%s) {}", unknownName(r.dir), name, r.s.paramTypes(method)),
	)
}

func (r renderer) validate() genStep {
	validateCase := func(t types.Type, _ string) genCase {
		return lang.Case(typ(t), lang.Stmt(
			"return %s.Validate(%s)", genhelper.Ref("x"), genhelper.Ref("stopOnFirstError"),
		))
	}

	cases := opiter.SlicesValues([]genCase{
		lang.Case(lang.Expr("nil"), lang.Stmt("return %s", r.noVariant())),
		lang.Case(lang.Expr("%s", unknownName(r.dir)), lang.Steps(
			lang.If(
				lang.Expr("%s.err != nil", genhelper.Ref("x")),
				lang.Stmt("return %s.err", genhelper.Ref("x")),
				nil,
			),
			emptyLine,
			lang.Stmt(
				"return %s", validatorError("ErrOneOf", r.dir.name+" holds an unknown variant"),
			),
		)),
	}).
		Concat(
			opiter.WrapSeq2(r.variants()).
				Filter(func(t types.Type, _ string) bool { return hasValidate(t) }).
				Assemble(validateCase),
		).
		CollectSlice()

	return lang.DocFunc(
		doc(
			"Validate reports a %s holding no variant or a %s, and calls the Validate "+
				"method of the variant %s holds where it has one.",
			r.dir.name, unknownName(r.dir), genhelper.Ref("v"),
		),
		lang.Expr(
			"func (%s %s) Validate(%s bool) error",
			genhelper.Decl("v"), r.dir.name, genhelper.Decl("stopOnFirstError"),
		),
		r.typeSwitch(cases),
		emptyLine,
		lang.Stmt("return nil"),
	)
}

// typeSwitch returns the switch over the type of the variant the receiver
// v holds, which it declares as x.
func (r renderer) typeSwitch(cases []genCase) genStep {
	return lang.Switch(
		lang.Expr("%s := %s.value.(type)", genhelper.Decl("x"), genhelper.Ref("v")),
		cases...,
	)
}

// variants yields the type of each variant and its tag value.
func (r renderer) variants() iter.Seq2[types.Type, string] {
	return func(yield func(types.Type, string) bool) {
		method, _ := ifaceMethod(r.spec)
		iface, _ := r.s.iface(r.spec)

		for _, v := range r.dir.variants {
			t, _ := r.s.variantType(r.in, iface, method.Names[0].Name, v)
			tag, _ := tagValue(v)

			if !yield(t, tag) {
				return
			}
		}
	}
}

// ifaceType spells the interface type spec declares.
func (r renderer) ifaceType() genExpr {
	return func(c genCtx) (string, error) {
		tn, err := r.s.typeName(r.spec.Name.Name)
		if err != nil {
			return "", err
		}

		return c.Package().Type(tn.Type())
	}
}

// validatorError spells the error of the validator kind named kind with
// the message msg.
func validatorError(kind, msg string) genExpr {
	return lang.Expr("%s(%s, %q)", qual(validatorPath, "New"), qual(validatorPath, kind), msg)
}

func (r renderer) noVariant() genExpr {
	return validatorError("ErrNil", r.dir.name+" holds no variant")
}

// paramTypes spells the parameter types of method, as the file of s
// spells them, without names.
func (s source) paramTypes(method *ast.Field) string {
	var out []string

	for _, p := range method.Type.(*ast.FuncType).Params.List {
		text := string(s.src[s.offset(p.Type.Pos()):s.offset(p.Type.End())])
		for range max(1, len(p.Names)) {
			out = append(out, text)
		}
	}

	return strings.Join(out, ", ")
}

// hasValidate reports whether a variant of type t has the method
// Validate(bool) error, on its value or its pointer: a variable of t in a
// type switch is addressable.
func hasValidate(t types.Type) bool {
	if _, ok := t.(*types.Pointer); !ok {
		t = types.NewPointer(t)
	}

	sel := types.NewMethodSet(t).Lookup(nil, "Validate")
	if sel == nil {
		return false
	}

	sig, ok := sel.Type().(*types.Signature)

	return ok && sig.Params().Len() == 1 && sig.Results().Len() == 1 &&
		types.Identical(sig.Params().At(0).Type(), types.Typ[types.Bool]) &&
		types.Identical(sig.Results().At(0).Type(), types.Universe.Lookup("error").Type())
}
