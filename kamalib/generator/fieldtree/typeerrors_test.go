package fieldtree

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/genext"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
	_ "github.com/ngicks/kama/kamalib/proc/overlayfs"
	"github.com/ngicks/kama/kamalib/workflow"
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

// TestTypeErrorsUnresolvedHeld fails on a field whose type is a named
// type or an alias holding a type that does not resolve, naming the field.
// The same fields resolving draw.
func TestTypeErrorsUnresolvedHeld(t *testing.T) {
	for name, decl := range map[string]string{
		"slice":            "type T []Missing",
		"alias":            "type T = Missing",
		"alias to a map":   "type T = map[string]Missing",
		"pointer to slice": "type T *[]Missing",
	} {
		t.Run(name, func(t *testing.T) {
			src := "package a\n\n//kama:fieldtree c\ntype C struct {\n\tN T `json:\"n\"`\n}\n\n"

			_, err := genTolerant(t, map[string]string{"a/a.go": src + decl + "\n"})
			assert.ErrorIs(t, err, typequery.ErrInvalidType)
			assert.ErrorContains(t, err, "C.N")

			texts, err := genTolerant(t, map[string]string{
				"a/a.go": src + strings.ReplaceAll(decl, "Missing", "string") + "\n",
			})
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(texts["c"], ".N"), texts["c"])
		})
	}
}

// TestTypeErrorsSetting runs the proc in a graph whose defaults set
// allow_type_errors. The step drawing with the default warns and draws, and
// a step setting it to false fails, without an unknown key either way.
func TestTypeErrorsSetting(t *testing.T) {
	dir := t.TempDir()

	for name, src := range map[string]string{
		"go.mod":   "module example.com/m\n\ngo 1.22\n",
		"a/a.go":   treeSrc,
		"a/use.go": "package a\n\nvar _ = CPartial{}\n",
	} {
		assert.NilError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		assert.NilError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644))
	}

	build := func(local map[string]any) *workflow.Graph {
		g, err := workflow.Spec{
			Version:  workflow.SpecVersion,
			Defaults: map[string]any{"allow_type_errors": true},
			Steps: map[string]workflow.Step{
				"root": {Proc: "overlayfs.open", Param: map[string]any{"root": dir}},
				"load": {Proc: "packages.load", In: workflow.Names{"root"}},
				"tree": {Proc: ProcKind(), In: workflow.Names{"load"}, Param: local},
			},
		}.Build(t.Context(), workflow.DefaultRegistry)
		assert.NilError(t, err)
		assert.Equal(t, len(g.Warnings()), 0, "%v", g.Warnings())

		return g
	}

	var warnings []error

	g := build(nil)
	assert.NilError(t, g.Run(t.Context(), workflow.ProgressControl{
		OnWarning: func(step string, w error) {
			if step == "tree" {
				warnings = append(warnings, w)
			}
		},
	}))
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)

	p, _ := g.Proc("tree")
	texts, ok := p.(*Proc).Texts()
	assert.Assert(t, ok)
	assert.Assert(t, strings.Contains(texts["c"], ".Name"))

	err := build(map[string]any{"allow_type_errors": false}).
		Run(t.Context(), workflow.ProgressControl{})
	assert.ErrorIs(t, err, base.ErrTypeErrors)
}
