package basic

import (
	"go/types"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/validator/ext"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// loaded is a Resolver knowing the packages pkgs.
type loaded struct {
	*ext.Registry
	pkgs []*types.Package
}

func (l loaded) Package(path string) (*types.Package, bool) {
	for _, p := range l.pkgs {
		if p.Path() == path {
			return p, true
		}
	}

	return nil, false
}

func TestQualifiedTypeArgs(t *testing.T) {
	pkg := types.NewPackage("example.com/gen/yaml.v3", "yaml")
	pkg.Scope().Insert(types.NewTypeName(0, pkg, "Item", types.Typ[types.String]))

	reg := loaded{Registry: ext.DefaultRegistry(), pkgs: []*types.Package{pkg}}

	for _, tc := range []struct {
		args spelled
		typ  string
		text string
		want ext.Rule
	}{
		{
			RefArgs{Type: "example.com/gen/yaml.v3.Item"},
			"example.com/gen/yaml.v3.Item",
			`ref("example.com/gen/yaml.v3.Item")`,
			RefOptions{Type: "Item", Path: "example.com/gen/yaml.v3"},
		},
		{
			DecodeArgs{Type: "example.com/gen/yaml.v3.Item"},
			"example.com/gen/yaml.v3.Item",
			`decode("example.com/gen/yaml.v3.Item")`,
			DecodeOptions{Type: "Item", Path: "example.com/gen/yaml.v3"},
		},
		{RefArgs{Type: "Tree"}, "Tree", `ref("Tree")`, RefOptions{Type: "Tree"}},
	} {
		c, err := tc.args.Call()
		assert.NilError(t, err)

		text := expr.Print([]expr.Arg{{Value: c}})
		assert.Equal(t, text, tc.text)

		parsed, err := expr.Parse(text)
		assert.NilError(t, err)

		var got RefArgs

		_, err = typeParams.Bind(reg, parsed[0].Value.(expr.Call), &got)
		assert.NilError(t, err)
		assert.Equal(t, got.Type, tc.typ)

		rule, err := ext.Resolve(reg, parsed[0].Value)
		assert.NilError(t, err)
		assert.DeepEqual(t, rule, tc.want)
	}
}
