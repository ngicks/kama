package basic

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"github.com/ngicks/kama/kamalib/generator/validator/ext"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// parseOperandArgs resolves the args of c, a validator whose args are its
// operands, through r.
func parseOperandArgs(r ext.Resolver, c expr.Call) ([]Operand, error) {
	args, err := operandArgs.Bind(r, c, nil)
	if err != nil {
		return nil, err
	}

	return ParseOperands(argValues(args), r)
}

// typeArg returns the arg of c, the type ref and decode take: "<name>"
// names a type of the generated package, which pkgPath leaves empty, and
// "<import path>.<name>" names an exported type of the package at the
// path, which r must know. The last dot after the last slash ends the
// path, since an element of an import path may hold dots, as gopkg.in/yaml.v3
// does, and a type name holds none.
func typeArg(r ext.Resolver, c expr.Call) (pkgPath, name string, err error) {
	var args RefArgs

	if _, err := typeParams.Bind(r, c, &args); err != nil {
		return "", "", err
	}

	if args.Type == "" {
		return "", "", argsError(fmt.Errorf("want a type name, as in %s(\"T\")", c.Name))
	}

	slash := strings.LastIndex(args.Type, "/")
	if dot := strings.LastIndex(args.Type[slash+1:], "."); dot >= 0 {
		pkgPath, name = args.Type[:slash+1+dot], args.Type[slash+1+dot+1:]
	} else {
		name = args.Type
	}

	if !token.IsIdentifier(name) {
		return "", "", argsError(fmt.Errorf("%q is no type name", args.Type))
	}

	if pkgPath == "" {
		return "", name, nil
	}

	if err := lookupType(r, pkgPath, name); err != nil {
		return "", "", argsError(err)
	}

	return pkgPath, name, nil
}

// lookupType reports why r does not know name as an exported type of the
// package at pkgPath. Its methods are not looked up: the run generating
// them may be the one generating the rule calling them.
func lookupType(r ext.Resolver, pkgPath, name string) error {
	pkg, ok := r.Package(pkgPath)
	if !ok {
		return fmt.Errorf(
			"package %q is not loaded; load it with the package naming the type",
			pkgPath,
		)
	}

	if !token.IsExported(name) {
		return fmt.Errorf(
			"%s.%s is unexported; a type of another package must be exported",
			pkgPath,
			name,
		)
	}

	if _, ok := pkg.Scope().Lookup(name).(*types.TypeName); !ok {
		return fmt.Errorf("package %q declares no type %s", pkgPath, name)
	}

	return nil
}

// qualifiedName spells name of the package at pkgPath as ref and decode
// take it.
func qualifiedName(pkgPath, name string) string {
	if pkgPath == "" {
		return name
	}

	return pkgPath + "." + name
}

// typeGen spells the type name of the package at pkgPath, importing the
// package unless it is the package the text lands in or pkgPath is empty.
// The import is asked for while the text renders only, since an import of
// the package of the file itself would be a cycle.
func typeGen(e ext.Emitter, pkgPath, name string) ext.Gen {
	if pkgPath == "" {
		return lang.Expr("%s", name)
	}

	ident := e.Import(pkgPath)

	return func(c ext.Context) (string, error) {
		if c.Package().Path == pkgPath {
			return name, nil
		}

		id, err := ident(c)
		if err != nil {
			return "", err
		}

		return id + "." + name, nil
	}
}

// typeParams are the parameters of ref and decode.
var typeParams = ext.Params{Positional: []string{"type"}}

var errNoComparison = errors.New("want one or more comparisons")
