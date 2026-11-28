package basic

import (
	"fmt"
	"go/types"

	"github.com/ngicks/kama/kamalib/generator/validator/ext"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// Ref is the validator //kama:validate ref("<type>"): the value converted to
// type, a type defined over raw JSON text, passes the Validate of type, as
// JSON Schema $ref applies the schema it names. type is the name of a type
// of the generated package, or "<import path>.<name>" naming an exported
// type of another package the run loaded, which the generated file
// imports.
// type names a type declaring Validate(bool) error, as one whose doc
// comment names validators does. A type may name itself, as ref("Tree")
// inside props in the doc comment of Tree does: each call validates a
// member or an element, so the recursion ends with the value.
//
// It applies to raw JSON text only, as IsRawJson tells. It returns the
// errors of that Validate. As an Annotator it calls ValidateEvaluated of
// type instead, which records what the validators of type evaluated and
// which the generator writes for every target of raw JSON text that is not
// generic. A type with a hand-written Validate needs a ValidateEvaluated of
// the same shape for ref to annotate through it.
type Ref struct{}

// Name returns "ref".
func (Ref) Name() string { return "ref" }

// RefArgs are the args of ref("<type>"), which Parse reads and Call spells.
type RefArgs struct {
	Type string `json:"type"`
}

// Call returns the call of ref spelling a.
func (a RefArgs) Call() (expr.Call, error) { return typeParams.Call(Ref{}.Name(), a) }

// RefOptions are the options of //kama:validate ref("<type>").
type RefOptions struct {
	// Type is the name of the type.
	Type string
	// Path is the import path of the package of the type. It is empty for
	// a type of the generated package.
	Path string
}

// Parse decodes the arg of c, the name of a type, qualified by the import
// path of its package for a type of another package.
func (Ref) Parse(c expr.Call, r ext.Resolver) (ext.Rule, error) {
	pkgPath, name, err := typeArg(r, c)
	if err != nil {
		return nil, err
	}

	return RefOptions{Type: name, Path: pkgPath}, nil
}

// Check accepts raw JSON text.
func (o RefOptions) Check(t types.Type) error {
	if !ext.IsRawJson(t) {
		return fmt.Errorf(
			"%s is no raw JSON text, which ref converts to %s",
			t,
			qualifiedName(o.Path, o.Type),
		)
	}

	return nil
}

// Emit calls Validate of the type on the value converted.
func (o RefOptions) Emit(e ext.Emitter, _ types.Type, v ext.Gen) (ext.Gen, error) {
	return lang.Expr(
		"%s(%s).Validate(%s)",
		typeGen(e, o.Path, o.Type),
		v,
		e.StopOnFirstError(),
	), nil
}

// Annotate calls ValidateEvaluated of the type on the value converted.
func (o RefOptions) Annotate(e ext.Emitter, _ types.Type, v, ev ext.Gen) (ext.Gen, error) {
	return lang.Expr(
		"%s(%s).ValidateEvaluated(%s, %s)",
		typeGen(e, o.Path, o.Type),
		v,
		e.StopOnFirstError(),
		ev,
	), nil
}
