package base_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/genmark"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/typegraph"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

const graphSrc = `package x

type S struct{ I I }

type I int

type Al = S

//kama:generated kama-x
type G struct{}
`

func TestTypeGraph(t *testing.T) {
	pkgs := base.SourcePackages(gentest.Load(t, map[string]string{"a.go": graphSrc}))
	pkgPath := pkgs[0].PkgPath

	reg := genmark.NewRegistry(base.ToolName)
	assert.NilError(t, reg.Register("kama-x"))

	g, err := base.TypeGraph(pkgs, reg)
	assert.NilError(t, err)

	for name, want := range map[string]bool{"S": true, "I": true, "G": false} {
		_, ok := g.Get(typegraph.NewQualifiedType(pkgPath, name))
		assert.Equal(t, ok, want, name)
	}
}

func TestMarkedTypeError(t *testing.T) {
	pkgs := base.SourcePackages(gentest.Load(t, map[string]string{"a.go": graphSrc}))
	pkgPath := pkgs[0].PkgPath

	reg := genmark.NewRegistry(base.ToolName)
	assert.NilError(t, reg.Register("kama-x"))

	g, err := base.TypeGraph(pkgs, reg)
	assert.NilError(t, err)

	errUnsupported := errors.New("unsupported")
	markedErr := func(name string) error {
		id := typegraph.NewQualifiedType(pkgPath, name)
		return base.MarkedTypeError(pkgs, reg, g, id, "a.go:1:1", errUnsupported)
	}

	assert.NilError(t, markedErr("S"))
	assert.NilError(t, markedErr("G"))

	err = markedErr("I")
	assert.ErrorIs(t, err, errUnsupported)
	assert.Error(
		t,
		err,
		"unsupported: a.go:1:1: "+pkgPath+".I has underlying type int; want a struct, slice or map",
	)

	err = markedErr("Al")
	assert.ErrorIs(t, err, errUnsupported)
	assert.Error(
		t,
		err,
		"unsupported: a.go:1:1: "+pkgPath+".Al is an alias; mark the type it denotes",
	)
}

func TestCheckTargets(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{"a/a.go": `package a

type T struct {
	C Child
	N int
}

type Child struct{ X []Missing }

type P[V Missing] struct{ V V }

type M map[string]Missing

type Ok struct{ N int }

type Unrelated struct{ X Missing }
`})
	load.AllowTypeErrors = true

	pkgs, err := gopackages.Load(context.Background(), f, load)
	assert.NilError(t, err)

	reg := genmark.NewRegistry(base.ToolName)

	g, err := base.TypeGraph(base.SourcePackages(pkgs), reg)
	assert.NilError(t, err)

	check := func(name string) error {
		n, ok := g.Get(typegraph.NewQualifiedType(pkgs[0].PkgPath, name))
		assert.Assert(t, ok, name)

		return base.CheckTargets(slices.Values([]*typegraph.Node{n}))
	}

	for name, want := range map[string]string{
		"T": ".Child.X",
		"P": ".P type parameter V",
		"M": ".M",
	} {
		err := check(name)
		assert.ErrorIs(t, err, typequery.ErrInvalidType, name)
		assert.ErrorContains(t, err, want, name)
	}

	assert.NilError(t, check("Ok"))
}
