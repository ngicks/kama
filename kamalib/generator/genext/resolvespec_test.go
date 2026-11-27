package genext

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// TestResolveSpecInvalid fails on a field or a method a type spec names
// whose type did not resolve, as a package loaded with allow_type_errors
// holds it. The specs resolving give their types.
func TestResolveSpecInvalid(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", `package p

type Box struct {
	v   int
	bad Missing
}

func (Box) Get() int { return 0 }

func (Box) Gone() Missing { return nil }
`, 0)
	assert.NilError(t, err)

	conf := types.Config{Error: func(error) {}}
	pkg, _ := conf.Check("p", fset, []*ast.File{f}, nil)
	named := pkg.Scope().Lookup("Box").Type().(*types.Named)

	for _, spec := range []string{".v", ".Get"} {
		got, err := resolveSpec(named, spec)
		assert.NilError(t, err, spec)
		assert.Assert(t, types.Identical(got, types.Typ[types.Int]), spec)
	}

	for _, spec := range []string{".bad", ".Gone"} {
		_, err := resolveSpec(named, spec)
		assert.ErrorIs(t, err, typequery.ErrInvalidType, spec)
		assert.ErrorContains(t, err, spec[1:]+" of Box", spec)
	}
}
