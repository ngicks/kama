package validator

import (
	"errors"
	"fmt"
	"go/types"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/base/filescope"
)

// renderPackage returns the files of pkg generated from the source files
// srcs and the helpers files they call, with absolute paths.
func renderPackage(
	sel *selection,
	pkg *packages.Package,
	srcs []string,
) ([]base.Composed, error) {
	helpers := newHelperSet()

	var (
		out     []base.Composed
		callers []base.Caller
		errs    []error
	)

	for _, src := range srcs {
		c, e, err := renderFile(sel, pkg, src, helpers)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		nodes := sel.targetsIn(src)
		callers = append(callers, base.Caller{Src: src, File: nodes[0].Detail.File, Uses: e.uses})
		out = append(out, c)
	}

	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	dir := filepath.Dir(srcs[0])
	hosts := base.HostShared(
		naming, helperKind, filepath.Join(dir, base.PackageFile(pkg, HelpersFile)), callers,
	)

	names := opiter.SlicesValues(hosts).
		FlatMap(func(h base.Host) iter.Seq[string] { return slices.Values(h.Names) }).
		CollectSlice()

	if err := errors.Join(
		checkHelperNames(sel, pkg, names),
		checkTypeParamNames(sel, pkg, names),
	); err != nil {
		return nil, err
	}

	for _, hf := range hosts {
		c, err := renderHelpers(pkg, hf, helpers)
		if err != nil {
			return nil, err
		}

		out = append(out, c)
	}

	if err := base.CheckPredeclared(pkg, out, ErrConflict); err != nil {
		return nil, err
	}

	return out, nil
}

// renderFile returns the file of the Validate methods of the targets the
// source file src declares. A first render asks for the packages the methods spell by path;
// when the file cannot import one of them yet, a second render requires
// them, as an import required but not spelled would not compile.
func renderFile(
	sel *selection,
	pkg *packages.Package,
	src string,
	helpers *helperSet,
) (base.Composed, *emitter, error) {
	var require []string

	for {
		c, e, err := renderFileWith(sel, pkg, src, helpers, require)
		if err != nil {
			return base.Composed{}, nil, err
		}

		if !e.missing(require) {
			return c, e, nil
		}

		require = slices.Sorted(maps.Keys(e.imports))
	}
}

func renderFileWith(
	sel *selection,
	pkg *packages.Package,
	src string,
	helpers *helperSet,
	require []string,
) (base.Composed, *emitter, error) {
	nodes := sel.targetsIn(src)
	reserve := slices.Clone(fixedNames)

	for _, n := range nodes {
		tparams := base.MethodTypeParams(pkg.Types.Scope(), n.Detail.Type.TypeParams(), fixedNames)
		for _, tp := range tparams {
			reserve = append(reserve, tp, validateRole(tp))
		}
	}

	scope, err := filescope.New(pkg, reserve, require, loadedTypes(sel.pkgs)...)
	if err != nil {
		return base.Composed{}, nil, err
	}

	e := newEmitter(scope, helpers)

	var (
		text strings.Builder
		errs []error
	)

	for _, n := range nodes {
		forms := []*writer{{emitter: e, sel: sel, n: n}}
		if sel.hasShallow(n.Detail.Type) {
			forms = append(forms, &writer{emitter: e, sel: sel, n: n, shallow: true})
		}

		if hasEvaluated(n.Detail.Type) {
			forms = append(forms, &writer{emitter: e, sel: sel, n: n, evaluated: true})
		}

		for _, w := range forms {
			m, err := w.method()
			if err != nil {
				errs = append(errs, err)
				break
			}

			text.WriteString(m)
			text.WriteString("\n")
		}
	}

	if err := errors.Join(errs...); err != nil {
		return base.Composed{}, nil, err
	}

	parts, err := filescope.ParseParts([]byte(text.String()))
	if err != nil {
		return base.Composed{}, nil, fmt.Errorf("validator: methods of %s: %w", src, err)
	}

	// The methods are declared on the source types, so they must build under
	// the same constraint. A constraint in the file name is kept by the
	// output name.
	line, _ := base.BuildConstraint(nodes[0].Detail.File)

	return base.Composed{
		Path:            naming.SourceFile(src),
		BuildConstraint: line,
		Package:         pkg.Name,
		Imports:         scope.Imports,
		Parts:           parts,
	}, e, nil
}

// loadedTypes returns the type information of pkgs and of the packages they
// import, which name the packages a file requires by path.
func loadedTypes(pkgs []*packages.Package) []*types.Package {
	var out []*types.Package

	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if p.Types != nil {
			out = append(out, p.Types)
		}
	})

	return out
}
