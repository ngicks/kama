package enum

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// constDecls returns the declarations of dir, a const enum on spec,
// rendered in c: the const declaration and the func reporting whether a
// value is one of the constants. Each declaration carries the mark, since
// a run strips marked declarations one by one.
func (s source) constDecls(
	env base.Env,
	c genCtx,
	spec *ast.TypeSpec,
	dir directive,
) (string, error) {
	typeName := spec.Name.Name

	tn, err := s.typeName(typeName)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrConst, s.at(dir.pos), err)
	}

	if types.IsInterface(tn.Type()) {
		return "", fmt.Errorf(
			"%w: %s: %s is an interface; a const enum needs another type, and a tagged enum tagged",
			ErrConst, s.at(dir.pos), typeName,
		)
	}

	if dir.export {
		s.warnExport(env, typeName, dir.pos)
	}

	prefix := constPrefix(typeName, dir)

	if err := s.unowned(env, constDeclNames(typeName, dir)); err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrConst, s.at(dir.pos), err)
	}

	specs := make([]genStep, 0, len(dir.variants))

	for _, v := range dir.variants {
		name := prefix + v.name
		if !token.IsIdentifier(name) {
			return "", fmt.Errorf(
				"%w: %s: %s is no Go identifier", ErrConst, s.at(v.pos), strconv.Quote(name),
			)
		}

		value, err := constValue(v, isString(tn.Type()))
		if err != nil {
			return "", fmt.Errorf("%w: %s: %w", ErrConst, s.at(v.pos), err)
		}

		specs = append(specs, lang.Stmt("%s %s = %s", name, typ(tn.Type()), value))
	}

	text, err := renderDecls(
		c,
		lang.Steps(slices.Concat(
			[]genStep{
				lang.Line(lang.Comment(lang.Expr("%s", GeneratorId().Marker()))),
				lang.Stmt("const ("),
			},
			specs,
			[]genStep{lang.Stmt(")")},
		)...),
		isFunc(prefix, tn, dir),
	)
	if err != nil {
		return "", fmt.Errorf("enum: %s: %w", s.at(dir.pos), err)
	}

	return text, nil
}

// constDeclNames returns the names the declarations of dir, a const enum
// on the type typeName, declare: the constants and the func.
func constDeclNames(typeName string, dir directive) []string {
	prefix := constPrefix(typeName, dir)
	return append(constNames(prefix, dir), isName(prefix, typeName))
}

// constPrefix returns the start of the names of the constants of dir on
// the type typeName: typeName, with its first letter upper case under the
// option export where that letter has an upper case.
func constPrefix(typeName string, dir directive) string {
	if !dir.export {
		return typeName
	}

	up, _ := upperFirst(typeName)

	return up
}

// isName returns the name of the func reporting whether a value is a
// constant of typeName, whose constants start with prefix: Is<prefix> for
// exported constants, and is<TypeName> with the first letter of typeName
// upper case where it has one otherwise.
func isName(prefix, typeName string) string {
	if token.IsExported(prefix) {
		return "Is" + prefix
	}

	up, _ := upperFirst(typeName)

	return "is" + up
}

// isFunc returns the func reporting whether a value is a constant of tn,
// whose constants start with prefix.
//
// It compares the value with each constant in turn. A switch listing the
// constants does not compile when two variants share a value, which the
// generator cannot tell since it does not evaluate the values.
func isFunc(prefix string, tn *types.TypeName, dir directive) genStep {
	name := isName(prefix, tn.Name())

	comparisons := opiter.SlicesValues(constNames(prefix, dir)).
		Map(isConstant).
		CollectSlice()

	return lang.DocFunc(
		doc(
			"%s reports whether %s is one of the constants of %s.",
			name,
			genhelper.Ref("v"),
			tn.Name(),
		),
		lang.Expr("func %s(%s %s) bool", name, genhelper.Decl("v"), typ(tn.Type())),
		lang.Stmt("return %s", lang.Join(" ||\n", comparisons...)),
	)
}

// isConstant spells the comparison of the parameter v of the func of
// isFunc with the constant named constant.
func isConstant(constant string) genExpr {
	return lang.Expr("%s == %s", genhelper.Ref("v"), constant)
}

// typeName returns the type the package of s declares as name.
func (s source) typeName(name string) (*types.TypeName, error) {
	if s.pkg.Types == nil {
		return nil, fmt.Errorf("the package %s has no types", s.pkg.PkgPath)
	}

	tn, ok := s.pkg.Types.Scope().Lookup(name).(*types.TypeName)
	if !ok {
		return nil, fmt.Errorf(
			"the package %s as loaded declares no type %s; load it after the step writing it",
			s.pkg.PkgPath, name,
		)
	}

	// A type kept under allow_type_errors that did not resolve tells nothing
	// of its underlying type.
	if err := typequery.CheckValid(tn.Type()); err != nil {
		return nil, fmt.Errorf("%s does not type-check: %w", name, err)
	}

	return tn, nil
}

// unowned reports the names of the package of s that a declaration
// carrying no generated mark declares, which the generator would declare
// again.
func (s source) unowned(env base.Env, names []string) error {
	objs := base.UnownedDecls(s.pkg, env.Registry, names)
	if len(objs) == 0 {
		return nil
	}

	spelled := opiter.SlicesValues(objs).
		Map(func(o types.Object) string { return o.Name() }).
		CollectSlice()

	return fmt.Errorf(
		"%s declared by hand; the generator declares them", strings.Join(spelled, ", "),
	)
}

// constNames returns the names of the constants of dir whose names start
// with prefix.
func constNames(prefix string, dir directive) []string {
	return opiter.SlicesValues(dir.variants).
		Map(func(v variant) string { return prefix + v.name }).
		CollectSlice()
}

// warnExport warns when the first letter of name, a type name under the
// option export, has no upper case.
func (s source) warnExport(env base.Env, name string, pos token.Pos) {
	if _, ok := upperFirst(name); !ok {
		env.Reporter.Warn(fmt.Errorf(
			"%w: %s: the first letter of %s has no upper case; the names keep it",
			ErrExport, s.at(pos), name,
		))
	}
}

// upperFirst returns name with its first letter upper case, and false with
// name when the letter has no upper case.
func upperFirst(name string) (string, bool) {
	r, size := utf8.DecodeRuneInString(name)
	if unicode.IsUpper(r) {
		return name, true
	}

	up := unicode.ToUpper(r)
	if up == r {
		return name, false
	}

	return string(up) + name[size:], true
}

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// constValue spells the value of v as Go does. An omitted value is the
// name of v, for a type whose underlying type is a string type only.
func constValue(v variant, isStr bool) (string, error) {
	switch x := v.value.(type) {
	case nil:
		if !isStr {
			return "", fmt.Errorf(
				"%s omits its value, which only a type of a string type may; write %s=value",
				v.name, v.name,
			)
		}

		return strconv.Quote(v.name), nil
	case expr.Number:
		return x.Text, nil
	case expr.String:
		return strconv.Quote(x.Value), nil
	case expr.Bool:
		return strconv.FormatBool(x.Value), nil
	case expr.Call:
		if !x.Parens && len(x.Args) == 0 && token.IsIdentifier(x.Name) {
			return x.Name, nil
		}
	}

	return "", fmt.Errorf(
		"the value of %s is %s; write a number, a string, True, False or a Go identifier",
		v.name, v.value,
	)
}
