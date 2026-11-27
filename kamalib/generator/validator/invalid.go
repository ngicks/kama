package validator

import (
	"errors"
	"fmt"
	"go/types"
	"slices"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/typegraph"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// checkInvalid returns an error for each type the selection reads outside
// the fields of the targets that holds a type the type checker could not
// resolve. base.CheckTargets has checked those fields.
//
// The predicates of the selection, such as implementor and reaches, answer
// false for a hole: a Validate whose signature does not resolve does not
// count, and a walk stops at an invalid element. A hole then shows as no
// Validate where the source has one, so checkInvalid runs before anything
// reads the answers:
//
//   - The methods implementorMethods names, on every type of g: an
//     implementor starts the trim, so a type no target holds still decides
//     which types get a Validate.
//   - The methods ruleMethods names, on every target, and the methods
//     readMethods names, on every named type reaches walks from a target.
//     The rules look them up on the values they validate.
//   - The underlying type of a pointer or array type of a package outside
//     the run that reaches walks through.
//
// Only the methods of these names count. A hand-written method of another
// name may refer to output that is not generated yet.
func (s *selection) checkInvalid(g *typegraph.Graph) error {
	var errs []error

	seen := map[*types.Named]bool{}

	nodes := opiter.WrapSeq2(g.All()).
		OmitF().
		Iter()

	for _, n := range typegraph.SortedNodes(nodes) {
		errs = append(errs, s.invalidMethods(n.Detail.Type, implementorMethods)...)
	}

	for _, n := range s.sorted() {
		errs = append(errs, s.invalidMethods(n.Detail.Type, ruleMethods)...)

		s.reachesLeaf(n.Detail.Type.Underlying(), func(leaf types.Type) bool {
			named, ok := leaf.(*types.Named)
			if !ok || seen[named] {
				return false
			}

			seen[named] = true

			for _, err := range s.invalidMethods(named, readMethods) {
				errs = append(errs, fmt.Errorf("%s holds %s: %w", n.Id, named, err))
			}

			if err := s.invalidForeign(named); err != nil {
				errs = append(errs, fmt.Errorf("%s holds %s: %w", n.Id, named, err))
			}

			return false
		})
	}

	return errors.Join(errs...)
}

// implementorMethods are the methods implementor reads.
var implementorMethods = []string{"Validate", shallowName}

// ruleMethods are the methods the rules look up by name on a value they
// validate.
var ruleMethods = []string{"IsZero", "IsNull", "RawJson"}

// readMethods are the methods the generator and the rules look up by name
// on a value they validate.
var readMethods = append(slices.Clone(implementorMethods), ruleMethods...)

// invalidMethods returns an error for each method of names in the method
// sets of named and of a pointer to it whose signature holds a type that
// did not resolve. A method the generator wrote is dropped and written
// again, so it does not count.
func (s *selection) invalidMethods(named *types.Named, names []string) []error {
	var errs []error

	seen := map[types.Object]bool{}

	for _, recv := range []types.Type{named, types.NewPointer(named)} {
		for _, name := range names {
			sel := types.NewMethodSet(recv).Lookup(named.Obj().Pkg(), name)
			if sel == nil || seen[sel.Obj()] || s.generated(sel.Obj()) {
				continue
			}

			seen[sel.Obj()] = true

			if err := typequery.CheckValid(sel.Type()); err != nil {
				errs = append(errs, fmt.Errorf("method %s of %s: %w", name, named, err))
			}
		}
	}

	return errs
}

// invalidForeign returns an error when named is a pointer or array type of
// a package outside the run, which reaches walks through, and its
// underlying type holds a type that did not resolve.
func (s *selection) invalidForeign(named *types.Named) error {
	if s.loaded(named.Obj().Pkg()) {
		return nil
	}

	switch named.Underlying().(type) {
	case *types.Pointer, *types.Array:
		return typequery.CheckValid(named.Underlying())
	}

	return nil
}
