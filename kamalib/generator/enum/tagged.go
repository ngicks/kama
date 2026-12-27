package enum

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// taggedDecls returns the declarations of dir, a tagged enum on spec,
// rendered in c after checking the interface and the variants.
func (s source) taggedDecls(
	env base.Env,
	in Input,
	c genCtx,
	spec *ast.TypeSpec,
	dir directive,
) (string, error) {
	fail := func(pos token.Pos, err error) (string, error) {
		return "", fmt.Errorf("%w: %s: %w", ErrTagged, s.at(pos), err)
	}

	method, err := ifaceMethod(spec)
	if err != nil {
		return fail(dir.pos, err)
	}

	iface, err := s.iface(spec)
	if err != nil {
		return fail(dir.pos, err)
	}

	if dir.name == spec.Name.Name {
		return fail(dir.pos, fmt.Errorf("the wrapper %s takes the name of the interface", dir.name))
	}

	if err := s.unowned(env, taggedNames(dir)); err != nil {
		return fail(dir.pos, err)
	}

	tags := map[string]variant{}

	var seen []types.Type

	for _, v := range dir.variants {
		t, err := s.variantType(in, iface, method.Names[0].Name, v)
		if err != nil {
			return fail(v.pos, err)
		}

		if slices.ContainsFunc(
			seen,
			func(prev types.Type) bool { return types.Identical(prev, t) },
		) {
			return fail(v.pos, fmt.Errorf("%s is the type of another variant", v.name))
		}

		seen = append(seen, t)

		tag, err := tagValue(v)
		if err != nil {
			return fail(v.pos, err)
		}

		if prev, ok := tags[tag]; ok {
			return fail(v.pos, fmt.Errorf(
				"the tag value %q of %s is the one of %s at %s",
				tag,
				v.name,
				prev.name,
				s.at(prev.pos),
			))
		}

		tags[tag] = v
	}

	text, err := s.renderTagged(in, c, spec, dir)
	if err != nil {
		return "", fmt.Errorf("enum: %s: %w", s.at(dir.pos), err)
	}

	return text, nil
}

// taggedNames returns the names the declarations of dir, a tagged enum,
// declare.
func taggedNames(dir directive) []string {
	return []string{dir.name, unknownName(dir), constructorName(dir)}
}

func unknownName(dir directive) string { return dir.name + "_Unknown" }

// constructorName returns New<Name> for an exported wrapper, and new<Name>
// with the first letter of Name upper case where it has one otherwise.
func constructorName(dir directive) string {
	if token.IsExported(dir.name) {
		return "New" + dir.name
	}

	up, _ := upperFirst(dir.name)

	return "new" + up
}

// ifaceMethod returns the one method of the interface spec declares. The
// interface embeds nothing, and the method has no results, so that the
// generated unknown variant implements it with an empty body.
func ifaceMethod(spec *ast.TypeSpec) (*ast.Field, error) {
	it, ok := spec.Type.(*ast.InterfaceType)
	if !ok {
		return nil, fmt.Errorf(
			"%s is no interface type; a tagged enum stands on an interface with one method",
			spec.Name.Name,
		)
	}

	fields := it.Methods.List
	if len(fields) != 1 || len(fields[0].Names) != 1 {
		return nil, fmt.Errorf(
			"the interface %s must declare exactly one method and embed nothing", spec.Name.Name,
		)
	}

	fn, ok := fields[0].Type.(*ast.FuncType)
	if !ok {
		return nil, fmt.Errorf("the interface %s must declare one method", spec.Name.Name)
	}

	if fn.Results != nil && len(fn.Results.List) > 0 {
		return nil, fmt.Errorf(
			"the method %s of %s has results; the unknown variant implements it with an empty body",
			fields[0].Names[0].Name, spec.Name.Name,
		)
	}

	return fields[0], nil
}

// iface returns the interface type spec declares, from the types of the
// package.
func (s source) iface(spec *ast.TypeSpec) (*types.Interface, error) {
	tn, err := s.typeName(spec.Name.Name)
	if err != nil {
		return nil, err
	}

	it, ok := tn.Type().Underlying().(*types.Interface)
	if !ok {
		return nil, fmt.Errorf("%s is no interface type", spec.Name.Name)
	}

	return it, nil
}

// variantType returns the type of v implementing iface, whose method is
// named method: the named type v names, or a pointer to it when only the
// pointer implements iface.
func (s source) variantType(
	in Input,
	iface *types.Interface,
	method string,
	v variant,
) (types.Type, error) {
	pkgPath, name := splitType(v.name)
	if pkgPath == "" {
		pkgPath = s.pkg.PkgPath
	}

	if pkgPath != s.pkg.PkgPath {
		switch {
		case !token.IsExported(name):
			return nil, fmt.Errorf(
				"%s is unexported; a type of another package must be exported",
				v.name,
			)
		case !token.IsExported(method):
			return nil, fmt.Errorf(
				"%s is of another package, which cannot implement the unexported method %s; "+
					"export the method", v.name, method,
			)
		}
	}

	vpkg, err := s.variantPackage(in, pkgPath)
	if err != nil {
		return nil, err
	}

	tn, ok := vpkg.Types.Scope().Lookup(name).(*types.TypeName)
	if !ok {
		return nil, fmt.Errorf("the package %s declares no type %s", pkgPath, name)
	}

	t := types.Unalias(tn.Type())

	switch named, ok := t.(*types.Named); {
	case !ok:
		return nil, fmt.Errorf("%s is no named type", v.name)
	case named.TypeParams().Len() > 0:
		return nil, fmt.Errorf("%s is generic; a variant is a type without type parameters", v.name)
	case types.IsInterface(t):
		return nil, fmt.Errorf("%s is an interface; a variant is a concrete type", v.name)
	case types.Implements(t, iface):
		return t, nil
	case types.Implements(types.NewPointer(t), iface):
		return types.NewPointer(t), nil
	}

	return nil, fmt.Errorf("neither %s nor a pointer to it implements the interface", v.name)
}

// variantPackage returns the loaded package at pkgPath, which belongs to
// the module of the package of s and does not import it.
func (s source) variantPackage(in Input, pkgPath string) (*packages.Package, error) {
	if pkgPath == s.pkg.PkgPath {
		return s.pkg, nil
	}

	var found *packages.Package

	packages.Visit(in.Pkgs, nil, func(p *packages.Package) {
		if p.PkgPath == pkgPath && found == nil {
			found = p
		}
	})

	switch {
	case found == nil || found.Types == nil:
		return nil, fmt.Errorf(
			"the package %s is not loaded; load it with the package of the directive", pkgPath,
		)
	case found.Module == nil || s.pkg.Module == nil:
		return nil, fmt.Errorf(
			"the package %s or %s belongs to no module; a variant belongs to the module of the "+
				"directive", pkgPath, s.pkg.PkgPath,
		)
	case found.Module.Path != s.pkg.Module.Path:
		return nil, fmt.Errorf(
			"the package %s belongs to the module %s; a variant belongs to the module %s of the "+
				"directive", pkgPath, found.Module.Path, s.pkg.Module.Path,
		)
	case imports(found, s.pkg.PkgPath):
		return nil, fmt.Errorf(
			"the package %s imports %s, which would import it back", pkgPath, s.pkg.PkgPath,
		)
	}

	return found, nil
}

// imports reports whether pkg imports the package at pkgPath, directly or
// not.
func imports(pkg *packages.Package, pkgPath string) bool {
	found := false

	packages.Visit([]*packages.Package{pkg}, func(p *packages.Package) bool {
		if p != pkg && p.PkgPath == pkgPath {
			found = true
		}

		return !found
	}, nil)

	return found
}

// tagValue returns the tag value of v: its string value, or the name of
// its type when it omits the value.
func tagValue(v variant) (string, error) {
	switch x := v.value.(type) {
	case nil:
		_, name := splitType(v.name)
		return name, nil
	case expr.String:
		// A missing tag reads as the empty string, so an empty tag value
		// would decode a value without a tag as this variant.
		if x.Value == "" {
			return "", fmt.Errorf("the tag value of %s is empty", v.name)
		}

		return x.Value, nil
	}

	return "", fmt.Errorf("the tag value of %s is %s; write a string", v.name, v.value)
}
