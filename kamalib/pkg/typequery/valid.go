package typequery

import (
	"errors"
	"fmt"
	"go/types"
)

// ErrInvalidType is wrapped by the error of CheckValid.
var ErrInvalidType = errors.New("typequery: invalid type")

// CheckValid returns an error wrapping ErrInvalidType when t holds a type
// the type checker could not resolve: the invalid basic type, a nil type,
// or a named type whose underlying type is invalid. The error spells the
// path from t to the invalid type, as in map[string]*Missing.
//
// It walks the types t spells: elements, keys, the parameters and results
// of a signature, the fields of a struct literal type, the methods and the
// embedded types of an interface literal type, the terms of a union, the
// type arguments of a named type or an alias, and the actual type of an
// alias. It does not walk the
// fields or the methods of a named type, so that a type holding a field
// that does not resolve fails only the generator descending into it, which
// calls CheckValid on that field.
//
// A package loaded with allow_type_errors holds invalid types where its
// source does not type-check. A generator calls CheckValid on every type of
// a target it reads before it reads it, so that it fails instead of taking
// the hole for the source.
func CheckValid(t types.Type) error {
	return checkValid(t, map[types.Type]bool{})
}

func checkValid(t types.Type, seen map[types.Type]bool) error {
	if t == nil {
		return fmt.Errorf("%w: no type", ErrInvalidType)
	}

	if seen[t] {
		return nil
	}

	seen[t] = true

	wrap := func(err error) error {
		if err == nil {
			return nil
		}

		return fmt.Errorf("%w (in %s)", err, t)
	}

	switch t := t.(type) {
	case *types.Basic:
		if t.Kind() == types.Invalid {
			return fmt.Errorf("%w: %s", ErrInvalidType, t)
		}

		return nil
	case *types.Alias:
		if err := checkArgs(t.TypeArgs(), seen); err != nil {
			return wrap(err)
		}

		// The alias object resolves even when its right side does not, so
		// output spelling the alias would hide the hole.
		return wrap(checkValid(types.Unalias(t), seen))
	case *types.Named:
		if b, ok := t.Underlying().(*types.Basic); ok && b.Kind() == types.Invalid {
			return fmt.Errorf("%w: the underlying type of %s", ErrInvalidType, t)
		}

		return wrap(checkArgs(t.TypeArgs(), seen))
	case *types.TypeParam:
		return nil
	case *types.Pointer:
		return wrap(checkValid(t.Elem(), seen))
	case *types.Slice:
		return wrap(checkValid(t.Elem(), seen))
	case *types.Array:
		return wrap(checkValid(t.Elem(), seen))
	case *types.Chan:
		return wrap(checkValid(t.Elem(), seen))
	case *types.Map:
		if err := checkValid(t.Key(), seen); err != nil {
			return wrap(err)
		}

		return wrap(checkValid(t.Elem(), seen))
	case *types.Signature:
		for _, tuple := range []*types.Tuple{t.Params(), t.Results()} {
			for v := range tuple.Variables() {
				if err := checkValid(v.Type(), seen); err != nil {
					return wrap(err)
				}
			}
		}

		return nil
	case *types.Struct:
		for f := range t.Fields() {
			if err := checkValid(f.Type(), seen); err != nil {
				return wrap(fmt.Errorf("field %s: %w", f.Name(), err))
			}
		}

		return nil
	case *types.Interface:
		for method := range t.ExplicitMethods() {
			if err := checkValid(method.Type(), seen); err != nil {
				return wrap(err)
			}
		}

		for etyp := range t.EmbeddedTypes() {
			if err := checkValid(etyp, seen); err != nil {
				return wrap(err)
			}
		}

		return nil
	case *types.Union:
		for term := range t.Terms() {
			if err := checkValid(term.Type(), seen); err != nil {
				return wrap(err)
			}
		}

		return nil
	default:
		return fmt.Errorf("%w: unknown type %T", ErrInvalidType, t)
	}
}

func checkArgs(args *types.TypeList, seen map[types.Type]bool) error {
	for t := range args.Types() {
		if err := checkValid(t, seen); err != nil {
			return err
		}
	}

	return nil
}
