package partial

import (
	"go/types"
	"reflect"
	"slices"
	"strconv"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/structtag"
)

// unknownKeysMethod is the name of the method listing the key paths of
// unknown members.
const unknownKeysMethod = "UnknownKeys"

// unknownKeysDoc documents UnknownKeys of a struct partial type.
const unknownKeysDoc = "UnknownKeys returns the key paths of the unknown members %s captured,\n" +
	"those of the values it holds included. The members its own unknown\n" +
	"member fallback captured come first in key order. The paths of each\n" +
	"field follow in field order. It returns nil when %s captured none."

// unknownKeysMethodOf writes UnknownKeys of the partial type of the struct
// st.
func (w *methodWriter) unknownKeysMethodOf(st *types.Struct) error {
	named := w.n.Detail.Type
	fallback := func(v *types.Var) bool { return isFallback(named, v) }

	// The members of the object itself lead, as a reader lists the keys of
	// a table before those of the tables in it.
	steps := opiter.WrapSeq(st.Fields()).
		Filter(fallback).
		Concat(
			opiter.WrapSeq(st.Fields()).
				Filter(func(v *types.Var) bool { return !fallback(v) }),
		).
		Filter(func(v *types.Var) bool { return v.Name() != "_" }).
		Map(func(v *types.Var) genStep { return w.fieldKeys(v) }).
		Filter(func(s genStep) bool { return s != nil }).
		CollectSlice()

	return w.function(
		docComment(unknownKeysDoc, lang.Name("p"), lang.Name("p")),
		lang.Expr("func (%s %s) UnknownKeys() [][]string", decl("p"), w.recv),
		unknownKeysBody(steps),
	)
}

// fieldKeys returns the steps appending to paths the key paths of the
// unknown members the partial field of v captured, or nil when it captures
// none. The members a fallback captured are members of the object itself.
func (w *methodWriter) fieldKeys(v *types.Var) genStep {
	m := w.p.matchField(w.n, v)
	src := fieldOf("p", partialField(v, m))

	if m.fallback {
		return w.unknownKeysOf(m, src, nil, 0)
	}

	name, ok := jsonMember(w.n.Detail.Type, v)
	if !ok {
		return nil
	}

	var prefix []genExpr
	if name != "" {
		prefix = []genExpr{lang.Expr("%s", strconv.Quote(name))}
	}

	return w.unknownKeysOf(m, src, prefix, 0)
}

// unknownKeysCollection writes UnknownKeys of a slice or map partial type,
// whose elements are of the source type source. key is the key type of a
// map, or nil for a slice.
func (w *methodWriter) unknownKeysCollection(key, source types.Type) error {
	doc := "UnknownKeys returns the key paths of the unknown members the elements\n" +
		"of %s captured, each below the index of its element, in index order. It\n" +
		"returns nil when they captured none."

	var steps genSteps

	if key == nil {
		step := w.unknownKeysOf(
			w.p.matchValue(source),
			lang.Name("e"),
			[]genExpr{w.indexText("i")},
			1,
		)
		if step != nil {
			steps = genSteps{lang.ForRange("i", "e", lang.Name("p"), step)}
		}
	} else {
		doc = "UnknownKeys returns the key paths of the unknown members the values\n" +
			"of %s captured, each below the key of its entry. A key of a string kind\n" +
			"gives its string, and any other key the text fmt.Sprint gives. The\n" +
			"entries are visited in the order of that text. It returns nil when they\n" +
			"captured none."

		step := w.unknownKeysOf(w.p.matchValue(source), lang.Name("e"),
			[]genExpr{w.keyText(key, lang.Name("k"))}, 1)
		if step != nil {
			loop, err := w.sortedKeys(key, lang.Name("p"), "k", genSteps{
				lang.Stmt("%s := %s[%s]", decl("e"), lang.Name("p"), lang.Name("k")),
				step,
			})
			if err != nil {
				return err
			}

			steps = genSteps{loop}
		}
	}

	return w.function(
		docComment(doc, lang.Name("p")),
		lang.Expr("func (%s %s) UnknownKeys() [][]string", decl("p"), w.recv),
		unknownKeysBody(steps),
	)
}

// unknownKeysBody returns the body of UnknownKeys running steps, which
// append to the local paths.
func unknownKeysBody(steps genSteps) genStep {
	if len(steps) == 0 {
		return lang.Stmt("return nil")
	}

	return genSteps{
		lang.Stmt("var %s [][]string", decl("paths")),
		steps,
		lang.Stmt("return %s", lang.Name("paths")),
	}
}

// unknownKeysOf returns the steps appending to paths the key paths of the
// unknown members src captured, each below prefix. src is the partial form
// of a value matched as m. It returns nil when src captures none. depth
// tells how many loops enclose the steps, so that the locals of a nested
// loop do not shadow those an enclosing loop puts in prefix.
func (w *methodWriter) unknownKeysOf(m match, src genExpr, prefix []genExpr, depth int) genStep {
	switch {
	case m.blank, m.kind == leafElastic:
		return nil
	case m.fallback:
		key := m.source.Underlying().(*types.Map).Key()
		k := depthRole("k", depth)

		loop, err := w.sortedKeys(
			key,
			src,
			k,
			appendPath(below(prefix, w.keyText(key, lang.Name(k)))...),
		)
		if err != nil {
			return lang.Fail(err)
		}

		return loop
	case m.embedded:
		return w.childKeys(lang.Expr("%s.UnknownKeys()", src), prefix, depth)
	case m.kind == leafPartial && m.ref:
		return lang.If(lang.Expr("%s.Value() != nil", src),
			w.childKeys(lang.Expr("%s.Value().UnknownKeys()", src), prefix, depth), nil)
	case m.kind == leafPartial:
		return w.childKeys(lang.Expr("%s.Value().UnknownKeys()", src), prefix, depth)
	}

	return w.heldKeys(m.leaf, lang.Expr("%s.Value()", src), false, prefix, depth)
}

// heldKeys returns the steps appending to paths the key paths of the
// unknown members src, a value of the type t held whole, captured, each
// below prefix. It returns nil when src captures none.
//
// A value whose type has the method UnknownKeys() [][]string reports
// through it. The elements of a slice, array or map of a type literal are
// visited for such values. A value of any other type captures none: the
// partial form holds it as written, and no field of it is known to hold
// unknown members. addressable tells whether src may call a method of the
// pointer type of t.
func (w *methodWriter) heldKeys(
	t types.Type,
	src genExpr,
	addressable bool,
	prefix []genExpr,
	depth int,
) genStep {
	switch {
	case reportsUnknownKeys(t):
		call := w.childKeys(lang.Expr("%s.UnknownKeys()", src), prefix, depth)
		if !nilable(t) {
			return call
		}

		return lang.If(lang.Expr("%s != nil", src), call, nil)
	case !addressable && reportsUnknownKeys(types.NewPointer(t)):
		x := depthRole("x", depth)

		return genSteps{
			lang.Stmt("%s := %s", decl(x), src),
			w.childKeys(lang.Expr("%s.UnknownKeys()", lang.Name(x)), prefix, depth),
		}
	case reportsUnknownKeys(types.NewPointer(t)):
		return w.childKeys(lang.Expr("%s.UnknownKeys()", src), prefix, depth)
	}

	i, e := depthRole("i", depth), depthRole("e", depth)

	switch u := types.Unalias(t).(type) {
	case *types.Slice, *types.Array:
		elem := u.(interface{ Elem() types.Type }).Elem()

		step := w.heldKeys(elem, lang.Name(e), true, below(prefix, w.indexText(i)), depth+1)
		if step == nil {
			return nil
		}

		return lang.ForRange(i, e, src, step)
	case *types.Map:
		k := depthRole("k", depth)

		step := w.heldKeys(
			u.Elem(),
			lang.Name(e),
			true,
			below(prefix, w.keyText(u.Key(), lang.Name(k))),
			depth+1,
		)
		if step == nil {
			return nil
		}

		loop, err := w.sortedKeys(u.Key(), src, k, genSteps{
			lang.Stmt("%s := %s[%s]", decl(e), src, lang.Name(k)),
			step,
		})
		if err != nil {
			return lang.Fail(err)
		}

		return loop
	}

	return nil
}

// childKeys returns the steps appending the key paths paths gives, each
// below prefix.
func (w *methodWriter) childKeys(paths genExpr, prefix []genExpr, depth int) genStep {
	if len(prefix) == 0 {
		return lang.Stmt("%s = append(%s, %s...)", lang.Name("paths"), lang.Name("paths"), paths)
	}

	y := depthRole("y", depth)

	// Each path gets a slice of its own, so that appending to one path of
	// the result never writes to another.
	return lang.ForRange("", y, paths, lang.Stmt(
		"%s = append(%s, append([]string{%s}, %s...))",
		lang.Name("paths"), lang.Name("paths"), lang.Join(", ", prefix...), lang.Name(y),
	))
}

// below returns prefix followed by elem in a new slice, so that the
// prefixes of sibling values never share an array.
func below(prefix []genExpr, elem genExpr) []genExpr {
	return slices.Concat(prefix, []genExpr{elem})
}

// indexText returns the path element of the slice index the local of role
// holds.
func (w *methodWriter) indexText(role string) genExpr {
	return lang.Expr("%s.Itoa(%s)", w.pkgIdent(strconvPath), lang.Name(role))
}

// appendPath returns the step appending the path of elems to paths.
func appendPath(elems ...genExpr) genStep {
	return lang.Stmt("%s = append(%s, []string{%s})",
		lang.Name("paths"), lang.Name("paths"), lang.Join(", ", elems...))
}

// sortedKeys returns the loop running body for each key of the map src,
// whose key type is key, with the local of role holding the key. The keys
// are visited in the order of the text keyText gives them.
func (w *methodWriter) sortedKeys(
	key types.Type,
	src genExpr,
	role string,
	body genStep,
) (genStep, error) {
	sorted := lang.Expr("%s.Sorted(%s.Keys(%s))", w.pkgIdent(slicesPath), w.pkgIdent(mapsPath), src)

	if !stringKind(key) {
		k, err := w.p.TypeString(key)
		if err != nil {
			return nil, err
		}

		// Any comparable type may key a map, so the keys are ordered by their
		// text rather than by cmp.Compare.
		fmtIdent := w.pkgIdent(fmtPath)
		sorted = lang.Expr(
			"%s.SortedFunc(%s.Keys(%s), func(a, b %s) int { "+
				"return %s.Compare(%s.Sprint(a), %s.Sprint(b)) })",
			w.pkgIdent(slicesPath), w.pkgIdent(mapsPath), src, k,
			w.pkgIdent(stringsPath), fmtIdent, fmtIdent,
		)
	}

	return lang.ForRange("", role, sorted, body), nil
}

// keyText returns the path element of the map key k of the type key: its
// string for a string kind, and the text fmt.Sprint gives otherwise.
func (w *methodWriter) keyText(key types.Type, k genExpr) genExpr {
	switch {
	case types.Identical(key, types.Typ[types.String]):
		return k
	case stringKind(key):
		return lang.Expr("string(%s)", k)
	}

	return lang.Expr("%s.Sprint(%s)", w.pkgIdent(fmtPath), k)
}

// depthRole returns the role of a local of a loop nested depth deep, so
// that a nested loop does not shadow the locals of its enclosing loops.
func depthRole(role string, depth int) string {
	if depth == 0 {
		return role
	}

	return role + strconv.Itoa(depth+1)
}

// stringKind reports whether t is of a string kind.
func stringKind(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// nilable reports whether a value of t may be nil, so that calling a
// method on it may panic.
func nilable(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Interface:
		return true
	}

	return false
}

// reportsUnknownKeys reports whether the method set of t has the method
// UnknownKeys() [][]string.
func reportsUnknownKeys(t types.Type) bool {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return false
	}

	sel := types.NewMethodSet(t).Lookup(nil, unknownKeysMethod)
	if sel == nil {
		return false
	}

	sig, ok := sel.Type().(*types.Signature)
	if !ok || sig.Params().Len() != 0 || sig.Results().Len() != 1 {
		return false
	}

	want := types.NewSlice(types.NewSlice(types.Typ[types.String]))

	return types.Identical(sig.Results().At(0).Type(), want)
}

// jsonMember returns the name encoding/json/v2 gives the field v of the
// struct target n as a member of its object, and false when it leaves v
// out: for the tag json:"-" and for an unexported field that is not
// embedded. The name is empty for an embedded field without a name in its
// tag, whose members encoders inline into the object.
func jsonMember(n *types.Named, v *types.Var) (string, bool) {
	tag := fieldTag(n, v)
	if reflect.StructTag(tag).Get("json") == "-" {
		return "", false
	}

	if !v.Embedded() && !v.Exported() {
		return "", false
	}

	name := ""

	if tags, err := structtag.Parse(reflect.StructTag(tag)); err == nil {
		_, name, _ = tags.Get("json", "")
	}

	// Encoders inline an embedded struct only. An embedded field of any
	// other type is a member named after its type.
	_, structField := deref(v.Type()).Underlying().(*types.Struct)
	inlined := v.Embedded() && structField

	if name == "" && !inlined {
		name = v.Name()
	}

	return name, true
}
