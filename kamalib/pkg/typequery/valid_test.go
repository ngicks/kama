package typequery

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"gotest.tools/v3/assert"
)

// checkPkg type-checks src, keeping the package despite its errors.
func checkPkg(t *testing.T, src string) *types.Package {
	t.Helper()

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	assert.NilError(t, err)

	conf := types.Config{Importer: importer.Default(), Error: func(error) {}}
	pkg, _ := conf.Check("p", fset, []*ast.File{f}, nil)

	return pkg
}

func TestCheckValid(t *testing.T) {
	pkg := checkPkg(t, `package p

type G[T any] struct{ V T }

type Missing2 Gone

type Ok struct {
	A map[string]*G[int]
	B func(int) (string, error)
	C interface{ M() []byte }
	D Broken
	E Pt
	F PtOk
}

type Pt = map[string]int

type PtOk = []G[int]

type PtGone = Gone

type PtsGone = map[string]Gone

type Broken struct{ X Gone }

type Bad struct {
	A map[string]*G[Gone]
	B []Gone
	C func(Gone)
	D Missing2
	E struct{ X Gone }
	F interface{ M() Gone }
	G PtGone
	H PtsGone
}
`)

	field := func(typ, name string) types.Type {
		st := pkg.Scope().Lookup(typ).Type().Underlying().(*types.Struct)
		for f := range st.Fields() {
			if f.Name() == name {
				return f.Type()
			}
		}

		t.Fatalf("no field %s.%s", typ, name)

		return nil
	}

	for _, name := range []string{"A", "B", "C", "D", "E", "F"} {
		assert.NilError(t, CheckValid(field("Ok", name)), name)
	}

	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
		assert.ErrorIs(t, CheckValid(field("Bad", name)), ErrInvalidType, name)
	}

	assert.ErrorIs(t, CheckValid(nil), ErrInvalidType)
	assert.ErrorContains(t, CheckValid(field("Bad", "E")), "field X")
}
