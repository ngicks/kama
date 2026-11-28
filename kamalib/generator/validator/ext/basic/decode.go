package basic

import (
	"fmt"
	"go/types"

	"github.com/ngicks/kama/kamalib/generator/validator/ext"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// Decode is the validator //kama:validate decode("<type>"): the value decodes
// into type, as JSON Schema $ref applies the schema it names. type names a
// type as ref takes it: a type of the generated package, or an exported
// type of another loaded package as "<import path>.<name>". The decoder of type must reject a value
// type does
// not admit, as the decoder of a struct the jsonschema generator declares
// does by calling its Validate. Decode never calls Validate itself: a
// decoder validating on decoding would validate a value twice, and a
// recursive value as many times as two to the power of its depth.
//
// It applies to raw JSON text only, as IsRawJson tells. Its error wraps
// validator.ErrDecode. It records no annotation.
type Decode struct{}

// Name returns "decode".
func (Decode) Name() string { return "decode" }

// DecodeArgs are the args of decode("<type>"), which Parse reads and Call spells.
type DecodeArgs RefArgs

// Call returns the call of decode spelling a.
func (a DecodeArgs) Call() (expr.Call, error) { return typeParams.Call(Decode{}.Name(), a) }

// DecodeOptions are the options of //kama:validate decode("<type>").
type DecodeOptions struct {
	// Type is the name of the type.
	Type string
	// Path is the import path of the package of the type. It is empty for
	// a type of the generated package.
	Path string
}

// Parse decodes the arg of c, the name of a type, qualified by the import
// path of its package for a type of another package.
func (Decode) Parse(c expr.Call, r ext.Resolver) (ext.Rule, error) {
	pkgPath, name, err := typeArg(r, c)
	if err != nil {
		return nil, err
	}

	return DecodeOptions{Type: name, Path: pkgPath}, nil
}

// Check accepts raw JSON text.
func (o DecodeOptions) Check(t types.Type) error {
	if !ext.IsRawJson(t) {
		return fmt.Errorf(
			"%s is no raw JSON text, which decode decodes into %s",
			t,
			qualifiedName(o.Path, o.Type),
		)
	}

	return nil
}

// Emit calls rawjson.Decode of the type.
func (o DecodeOptions) Emit(e ext.Emitter, _ types.Type, v ext.Gen) (ext.Gen, error) {
	return lang.Expr(
		"%s.Decode[%s](%s)",
		e.Import(ext.RawJsonPath),
		typeGen(e, o.Path, o.Type),
		v,
	), nil
}
