package base

import (
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"iter"
	"maps"
	"slices"

	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/pkg/genmark"
	"github.com/ngicks/kama/kamalib/pkg/typegraph"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// TypeGraph builds the type graph of pkgs, leaving out the types whose
// declarations carry the marker of a generator reg registers.
func TypeGraph(pkgs []*packages.Package, reg *genmark.Registry) (*typegraph.Graph, error) {
	return typegraph.New(pkgs, nil, func(_ *ast.TypeSpec, obj types.Object) (bool, error) {
		return !Generated(pkgs, reg, obj), nil
	})
}

// MarkedTypeError reports the type id, marked explicitly at origin, when
// a generator cannot generate code for it: an alias, which g, built by
// [TypeGraph] from pkgs and reg, has no node for, or a type of another kind
// than struct, slice and map. The error wraps unsupported. A type a
// generator wrote has no node either and is not reported.
func MarkedTypeError(
	pkgs []*packages.Package,
	reg *genmark.Registry,
	g *typegraph.Graph,
	id typegraph.QualifiedType,
	origin string,
	unsupported error,
) error {
	n, ok := g.Get(id)
	if !ok {
		if obj := typegraph.LookupType(pkgs, id); obj == nil || !Generated(pkgs, reg, obj) {
			return fmt.Errorf(
				"%w: %s: %s is an alias; mark the type it denotes",
				unsupported, origin, id,
			)
		}

		return nil
	}

	if !typequery.IsStructSliceOrMap(n.Detail.Type) {
		return fmt.Errorf(
			"%w: %s: %s has underlying type %s; want a struct, slice or map",
			unsupported, origin, id, n.Detail.Type.Underlying(),
		)
	}

	return nil
}

// CheckTargets returns an error for each type of targets, and each type
// they reach through the edges of their graph, that holds a type the type
// checker could not resolve: its underlying type, the type of a field, or
// the constraint of a type parameter. Each error names the type and the
// field and wraps typequery.ErrInvalidType.
//
// A package loaded with the setting allow_type_errors holds such types
// where its source does not type-check. A generator reading the types of
// its targets calls CheckTargets before it reads them, so that a hole in
// the type information fails the run instead of reaching the output. The
// types it does not reach, such as a hand-written type with an error that
// no target refers to, stay unchecked.
func CheckTargets(targets iter.Seq[*typegraph.Node]) error {
	seen := map[typegraph.QualifiedType]bool{}

	var (
		errs  []error
		visit func(n *typegraph.Node)
	)

	visit = func(n *typegraph.Node) {
		if seen[n.Id] {
			return
		}

		seen[n.Id] = true
		errs = append(errs, checkNode(n)...)

		children := slices.SortedFunc(
			maps.Keys(n.Children),
			func(a, b typegraph.QualifiedType) int {
				return cmp.Compare(a.String(), b.String())
			},
		)

		for _, id := range children {
			visit(n.Children[id].Child)
		}
	}

	nodes := slices.SortedFunc(targets, func(a, b *typegraph.Node) int {
		return cmp.Compare(a.Id.String(), b.Id.String())
	})

	for _, n := range nodes {
		visit(n)
	}

	return errors.Join(errs...)
}

// checkNode returns the errors of the types n reads.
func checkNode(n *typegraph.Node) []error {
	named := n.Detail.Type
	fset := n.Detail.Pkg.Fset

	fail := func(pos token.Pos, what string, err error) error {
		return fmt.Errorf("%s: %s%s: %w", fset.Position(pos), n.Id, what, err)
	}

	var errs []error

	for tp := range named.TypeParams().TypeParams() {
		if err := typequery.CheckValid(tp.Constraint()); err != nil {
			errs = append(errs, fail(tp.Obj().Pos(), " type parameter "+tp.Obj().Name(), err))
		}
	}

	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		if err := typequery.CheckValid(named.Underlying()); err != nil {
			errs = append(errs, fail(named.Obj().Pos(), "", err))
		}

		return errs
	}

	for f := range st.Fields() {
		if err := typequery.CheckValid(f.Type()); err != nil {
			errs = append(errs, fail(f.Pos(), "."+f.Name(), err))
		}
	}

	return errs
}
