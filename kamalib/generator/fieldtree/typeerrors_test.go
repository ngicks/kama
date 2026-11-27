package fieldtree

import (
	"context"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/genext"
	"github.com/ngicks/kama/kamalib/generator/utils/base"
	"github.com/ngicks/kama/kamalib/generator/utils/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// genTolerant loads files keeping type errors, as packages.load does with
// the setting allow_type_errors, and runs Generate on them.
func genTolerant(t *testing.T, files map[string]string) (Texts, error) {
	t.Helper()

	f, load := gentest.Stage(t, files)
	load.AllowTypeErrors = true

	pkgs, err := gopackages.Load(context.Background(), f, load)
	assert.NilError(t, err)

	return Generate(Input{
		Pkgs:     base.SourcePackages(pkgs),
		Registry: genext.DefaultRegistry(),
	}, func(error) {})
}

const treeSrc = "package a\n\n//kama:fieldtree c\n" +
	"type C struct {\n\tName string `json:\"name\"`\n}\n"

// TestTypeErrorsTolerated draws the tree of a target in a package whose
// hand-written code refers to a generated name that is stale or missing,
// or holds an unrelated error.
func TestTypeErrorsTolerated(t *testing.T) {
	texts, err := genTolerant(t, map[string]string{
		"a/a.go":   treeSrc,
		"a/use.go": "package a\n\nvar _ = CPartial{}.Old\n\ntype Broken struct{ X Gone }\n",
	})
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(texts["c"], ".Name  string"), texts["c"])
}

// TestTypeErrorsUnresolvedField fails on a field whose type does not
// resolve, directly or in a struct a field holds, naming the field.
func TestTypeErrorsUnresolvedField(t *testing.T) {
	_, err := genTolerant(t, map[string]string{
		"a/a.go": "package a\n\n//kama:fieldtree c\ntype C struct {\n\tIn []Inner\n}\n\n" +
			"type Inner struct{ X map[string]Missing }\n",
	})
	assert.ErrorIs(t, err, typequery.ErrInvalidType)
	assert.ErrorContains(t, err, "C.In.X")
}
