package partial

import (
	"cmp"
	"errors"
	"fmt"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/ngicks/opiter"

	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/base/filescope"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/importdecl"
	"github.com/ngicks/kama/kamalib/pkg/typegraph"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// FlagSetFile is the name of the file declaring the flag set interfaces
// the flag methods of a package take. The generator writes it again on
// every run into every package holding targets. An external test package
// takes the name with the _test suffix, as base.PackageFile gives it.
const FlagSetFile = "zz_gen.flagset.kama_partial.go"

const (
	// flagSetName is the interface declared in FlagSetFile that *FlagSet of
	// the standard flag package implements.
	flagSetName = "PartialFlagSet"
	// pflagSetName is the interface declared in FlagSetFile that *FlagSet of
	// github.com/spf13/pflag implements.
	pflagSetName = "PartialPFlagSet"
)

// flagSetNames are the interfaces declared in FlagSetFile.
var flagSetNames = []string{flagSetName, pflagSetName}

// flagMethodNames are the methods a partial type with flag options gets.
var flagMethodNames = []string{"RegisterFlags", "RegisterPFlags", "FromPFlagSet"}

// flagSetParams are the parameter names of the methods of
// flagSetNames, which import names must not shadow.
var flagSetParams = []string{"name", "shorthand", "value", "usage", "fn"}

// flagOption is the flag of a field.
type flagOption struct {
	name, short, usage string
	src                optionSource
}

// flagFromItems decodes the items of //kama:partial:flag.
func flagFromItems(items []expr.Arg) (flagOption, error) {
	args, err := keywordStrings(items)
	if err != nil {
		return flagOption{}, err
	}

	return flagFromArgs(args)
}

// flagFromOptions decodes an option file flag entry as the directive with
// the same args.
func flagFromOptions(f FlagOptions) (flagOption, error) {
	kv := map[string]string{"name": f.Name, "usage": f.Usage}
	if f.Short != "" {
		kv["short"] = f.Short
	}

	return flagFromArgs(kv)
}

func notFlagKey(k string) bool {
	switch k {
	case "name", "short", "usage":
		return false
	}

	return true
}

// flagFromArgs validates the args of //kama:partial:flag, keyed by name.
func flagFromArgs(kv map[string]string) (flagOption, error) {
	k := opiter.Min(
		opiter.MapsKeys(kv).
			Filter(notFlagKey),
	)

	if k.IsSome() {
		return flagOption{}, fmt.Errorf("unknown key %q; want name, short or usage", k.Value())
	}

	o := flagOption{name: kv["name"], short: kv["short"], usage: kv["usage"]}
	switch {
	case o.name == "":
		return flagOption{}, errors.New("name is required")
	case strings.HasPrefix(o.name, "-") || strings.ContainsFunc(o.name, invalidFlagRune):
		return flagOption{}, fmt.Errorf(
			"name %q; want no leading -, no space, no = and no control character", o.name,
		)
	}
	// pflag measures a shorthand in bytes and panics on more than one, so
	// a single non-ASCII rune is rejected too.
	if _, ok := kv["short"]; ok &&
		(len(o.short) != 1 || o.short == "-" || invalidFlagRune(rune(o.short[0])) ||
			o.short[0] >= 0x80) {
		return flagOption{}, fmt.Errorf(
			"short %q; want a single ASCII character other than -, space, = and control characters",
			o.short,
		)
	}

	return o, nil
}

func invalidFlagRune(r rune) bool {
	return r == '=' || unicode.IsSpace(r) || unicode.IsControl(r)
}

// flagKind is a flag type, and the methods of pflagSetName defining and
// reading a flag of it.
type flagKind struct {
	define, get string
	// value spells the flag value type in FlagSetFile, where $time. is
	// replaced by the identifier of the time import.
	value string
	zero  string
	// text parses the value with UnmarshalText.
	text bool
}

var (
	flagString   = flagKind{define: "StringP", get: "GetString", value: "string", zero: `""`}
	flagBool     = flagKind{define: "BoolP", get: "GetBool", value: "bool", zero: "false"}
	flagInt      = flagKind{define: "IntP", get: "GetInt", value: "int", zero: "0"}
	flagInt64    = flagKind{define: "Int64P", get: "GetInt64", value: "int64", zero: "0"}
	flagUint     = flagKind{define: "UintP", get: "GetUint", value: "uint", zero: "0"}
	flagUint64   = flagKind{define: "Uint64P", get: "GetUint64", value: "uint64", zero: "0"}
	flagFloat64  = flagKind{define: "Float64P", get: "GetFloat64", value: "float64", zero: "0"}
	flagDuration = flagKind{
		define: "DurationP", get: "GetDuration", value: "$time.Duration", zero: "0",
	}
	flagStringSlice = flagKind{
		define: "StringSliceP", get: "GetStringSlice", value: "[]string", zero: "nil",
	}
	flagStringToString = flagKind{
		define: "StringToStringP", get: "GetStringToString", value: "map[string]string",
		zero: "nil",
	}
	flagText = flagKind{
		define: "StringP", get: "GetString", value: "string", zero: `""`, text: true,
	}
)

var basicFlagKinds = map[types.BasicKind]flagKind{
	types.String:  flagString,
	types.Bool:    flagBool,
	types.Int:     flagInt,
	types.Int64:   flagInt64,
	types.Uint:    flagUint,
	types.Uint64:  flagUint64,
	types.Float64: flagFloat64,
}

// flagKinds are every flag kind a field can take.
var flagKinds = []flagKind{
	flagString, flagBool, flagInt, flagInt64, flagUint, flagUint64, flagFloat64,
	flagDuration, flagStringSlice, flagStringToString, flagText,
}

// flagSetSignatures returns the methods of flagSetName, keyed by name, with
// the signatures of the methods of *flag.FlagSet.
func flagSetSignatures() map[string]string {
	return map[string]string{
		"BoolFunc": "BoolFunc(name, usage string, fn func(string) error)",
		"Func":     "Func(name, usage string, fn func(string) error)",
	}
}

// pflagSetSignatures returns the methods of pflagSetName, keyed by name: the
// methods every flag kind calls, with the signatures of the methods of
// *pflag.FlagSet.
func pflagSetSignatures() map[string]string {
	out := map[string]string{"Changed": "Changed(name string) bool"}
	for _, k := range flagKinds {
		out[k.define] = fmt.Sprintf(
			"%s(name, shorthand string, value %s, usage string) *%s", k.define, k.value, k.value,
		)
		out[k.get] = fmt.Sprintf("%s(name string) (%s, error)", k.get, k.value)
	}

	return out
}

// flagField is a field with a flag option.
type flagField struct {
	flagOption
	// field is the name of the field the flag sets.
	field string
	kind  flagKind
	// conv spells the type a flag value converts to, or is empty when the
	// value has the type the field holds.
	conv string
	// typ spells the type a text flag value unmarshals to.
	typ string
}

// textUnmarshaler is encoding.TextUnmarshaler, built here since the
// packages a target refers to need not import encoding.
var textUnmarshaler = types.NewInterfaceType([]*types.Func{
	types.NewFunc(0, nil, "UnmarshalText", types.NewSignatureType(
		nil, nil, nil,
		types.NewTuple(types.NewVar(0, nil, "text", types.NewSlice(types.Typ[types.Byte]))),
		types.NewTuple(types.NewVar(0, nil, "", types.Universe.Lookup("error").Type())),
		false,
	)),
}, nil).Complete()

// flag returns the flag of the field v of n, matched as m, as its
// directive describes it, or nil when the field has no directive.
func (p *mapper) flag(n *typegraph.Node, v *types.Var, m match) (*flagField, error) {
	o, ok := p.sel.flagOf(fieldKeyOf(n.Id, v.Name()))
	if !ok {
		return nil, nil
	}

	bad := func(format string, args ...any) error {
		return fmt.Errorf(
			"%w: %s: %s on field %s: "+format,
			append([]any{
				ErrDirective, o.src.origin(), o.src.spelling(), fieldKeyOf(n.Id, v.Name()),
			}, args...)...,
		)
	}

	var t types.Type

	switch {
	case m.blank:
		return nil, bad("a blank field cannot be set")
	case m.fallback:
		return nil, bad("a field catching unknown members cannot be set")
	case m.kind == leafPartial:
		return nil, bad("the field holds a partial value; " +
			"flags apply to fields of the partial type itself, not to nested partial values")
	case m.kind == leafElastic:
		return nil, bad("unsupported type %s", m.source)
	case m.pointer():
		t = deref(m.source)
	case m.kind == leafOption, m.kind == leafUnd:
		t = m.leaf
	default:
		t = m.source
	}

	f := &flagField{flagOption: o, field: v.Name()}

	// setKind takes an UnmarshalText whose signature did not resolve for no
	// method at all, and the flag would parse the text form wrongly.
	if sel := types.NewMethodSet(types.NewPointer(t)).Lookup(nil, "UnmarshalText"); sel != nil {
		if err := typequery.CheckValid(sel.Type()); err != nil {
			return nil, bad("method UnmarshalText of %s: %w", t, err)
		}
	}

	want, ok := f.setKind(t)
	if !ok {
		return nil, bad("unsupported type %s", t)
	}

	if f.kind.text {
		var err error
		if f.typ, err = p.TypeString(t); err != nil {
			return nil, err
		}
	}

	if !types.Identical(t, want) {
		var err error
		if f.conv, err = p.TypeString(t); err != nil {
			return nil, err
		}
	}

	return f, nil
}

// setKind sets the kind of the flag of a field holding t and returns the
// type of the values of the kind, which t converts from.
//
// time.Duration is checked before the underlying types since its
// underlying int64 would make it an int64 flag. A TextUnmarshaler is
// checked before them too, as its text form is what users type.
func (f *flagField) setKind(t types.Type) (types.Type, bool) {
	if typequery.IsNamed(t, "time", "Duration") {
		f.kind = flagDuration
		return t, true
	}

	if _, isPtr := t.Underlying().(*types.Pointer); !isPtr &&
		types.Implements(types.NewPointer(t), textUnmarshaler) {
		f.kind = flagText
		return t, true
	}

	str := types.Typ[types.String]

	switch u := t.Underlying().(type) {
	case *types.Basic:
		kind, ok := basicFlagKinds[u.Kind()]
		f.kind = kind

		return types.Typ[u.Kind()], ok
	case *types.Slice:
		f.kind = flagStringSlice
		return types.NewSlice(str), types.Identical(u.Elem(), str)
	case *types.Map:
		f.kind = flagStringToString

		return types.NewMap(str, str), types.Identical(u.Key(), str) &&
			types.Identical(u.Elem(), str)
	}

	return nil, false
}

// flagSteps returns the step each field of st with a flag option gets, in
// field order. step takes the flag of the field.
func (w *methodWriter) flagSteps(
	st *types.Struct,
	step func(fl *flagField) genStep,
) (genSteps, error) {
	var out genSteps

	for v := range st.Fields() {
		fl, err := w.p.flag(w.n, v, w.p.matchField(w.n, v))
		if err != nil {
			return nil, err
		}

		if fl != nil {
			out = append(out, step(fl))
		}
	}

	return out, nil
}

// flagMethods writes RegisterFlags, RegisterPFlags and FromPFlagSet for the
// fields of st with a flag option. It writes nothing when there are none.
func (w *methodWriter) flagMethods(st *types.Struct) error {
	bind, err := w.flagSteps(st, w.bindFlag)
	if err != nil {
		return err
	}

	if len(bind) == 0 {
		return nil
	}

	w.p.refs[flagSetName] = true
	w.p.refs[pflagSetName] = true

	err = w.function(
		docComment("RegisterFlags defines on %s a flag for each field of %s with a flag\n"+
			"option. The name of a flag is %s followed by the name of its option.\n"+
			"Parsing %s sets the fields of %s whose flags are given and leaves the other\n"+
			"fields as they are. A flag of a slice takes one element each time it is\n"+
			"given, and a flag of a map takes one key=value. Its first occurrence\n"+
			"replaces the value of the field, and later ones add to it. The flags have\n"+
			"no shorthand.",
			lang.Name("f"), lang.Name("p"), lang.Name("prefix"),
			lang.Name("f"), lang.Name("p")),
		lang.Expr("func (%s *%s) RegisterFlags(%s %s, %s string)",
			decl("p"), w.recv, decl("f"), flagSetName, decl("prefix")),
		bind,
	)
	if err != nil {
		return err
	}

	return w.pflagMethods(st)
}

// pflagMethods writes RegisterPFlags and FromPFlagSet for the fields of st
// with a flag option.
func (w *methodWriter) pflagMethods(st *types.Struct) error {
	register, err := w.flagSteps(st, registerFlag)
	if err != nil {
		return err
	}

	short, err := w.hasShorthand(st)
	if err != nil {
		return err
	}

	if short {
		register = append(shorthandFunc(), register...)
	}

	err = w.function(
		docComment("RegisterPFlags defines on %s a flag for each field of %s with a flag\n"+
			"option. The name of a flag is %s followed by the name of its option.\n"+
			"A flag gets its shorthand only when %s is empty. Every flag defaults\n"+
			"to the zero value; FromPFlagSet reads the flags back after %s is parsed.",
			lang.Name("f"), lang.Name("p"), lang.Name("prefix"), lang.Name("prefix"),
			lang.Name("f")),
		lang.Expr("func (%s *%s) RegisterPFlags(%s %s, %s string)",
			decl("p"), w.recv, decl("f"), pflagSetName, decl("prefix")),
		register,
	)
	if err != nil {
		return err
	}

	und, err := w.p.ident(typequery.UndPath)
	if err != nil {
		return err
	}

	fmtIdent, err := w.p.ident(fmtPath)
	if err != nil {
		return err
	}

	read, err := w.flagSteps(st, func(fl *flagField) genStep { return readFlag(fl, und, fmtIdent) })
	if err != nil {
		return err
	}

	return w.function(
		docComment("FromPFlagSet sets each field of %s with a flag option to the value of\n"+
			"its flag when the flag was set on %s. %s is the prefix RegisterPFlags\n"+
			"took. Other fields are left as they are, so merging %s onto another\n"+
			"partial value keeps the fields of the flags not set.",
			lang.Name("p"), lang.Name("f"), lang.Name("prefix"), lang.Name("p")),
		lang.Expr("func (%s *%s) FromPFlagSet(%s %s, %s string) error",
			decl("p"), w.recv, decl("f"), pflagSetName, decl("prefix")),
		read,
		lang.Stmt("return nil"),
	)
}

// bindFlag returns the statements defining the flag fl on the flag set f
// with a function setting the field of p.
func (w *methodWriter) bindFlag(fl *flagField) genStep {
	s, v, x := lang.Name("s"), lang.Name("v"), lang.Name("x")
	bits := lang.Expr("%s.IntSize", w.pkgIdent(strconvPath))
	fail := lang.If(lang.Expr("%s != nil", lang.Name("err")),
		lang.Stmt("return %s", lang.Name("err")), nil)

	// set assigns the value converted to conv, or as it is when conv is empty.
	set := func(conv string, value genExpr) genStep {
		if conv != "" {
			value = lang.Expr("%s(%s)", conv, value)
		}

		return lang.Stmt("%s = %s.Defined(%s)",
			fieldOf("p", fl.field), w.pkgIdent(typequery.UndPath), value)
	}
	parsed := func(conv string, call genExpr) genSteps {
		return genSteps{
			lang.Stmt("%s, %s := %s", decl("v"), decl("err"), call),
			fail,
			set(conv, v),
		}
	}
	integer := func(parse, conv string, bits any) genSteps {
		return parsed(conv, lang.Expr("%s.%s(%s, 0, %v)", w.pkgIdent(strconvPath), parse, s, bits))
	}

	switch fl.kind {
	case flagString:
		return flagFunc("Func", fl, set(fl.conv, s))
	case flagBool:
		return flagFunc("BoolFunc", fl,
			parsed(fl.conv, lang.Expr("%s.ParseBool(%s)", w.pkgIdent(strconvPath), s)))
	case flagInt:
		return flagFunc("Func", fl, integer("ParseInt", cmp.Or(fl.conv, "int"), bits))
	case flagInt64:
		return flagFunc("Func", fl, integer("ParseInt", fl.conv, 64))
	case flagUint:
		return flagFunc("Func", fl, integer("ParseUint", cmp.Or(fl.conv, "uint"), bits))
	case flagUint64:
		return flagFunc("Func", fl, integer("ParseUint", fl.conv, 64))
	case flagFloat64:
		return flagFunc("Func", fl,
			parsed(fl.conv, lang.Expr("%s.ParseFloat(%s, 64)", w.pkgIdent(strconvPath), s)))
	case flagDuration:
		return flagFunc("Func", fl,
			parsed(fl.conv, lang.Expr("%s.ParseDuration(%s)", w.pkgIdent(timePath), s)))
	case flagText:
		return flagFunc("Func", fl, genSteps{
			lang.Stmt("var %s %s", decl("x"), fl.typ),
			lang.Stmt("%s := %s.UnmarshalText([]byte(%s))", decl("err"), x, s),
			fail,
			set(fl.conv, x),
		})
	}

	// The method holds the values given so far. The field cannot tell them
	// from a value it held before, which the first occurrence replaces.
	given := "given" + fl.field

	switch fl.kind {
	case flagStringSlice:
		return genSteps{
			lang.Stmt("var %s []string", decl(given)),
			flagFunc("Func", fl, genSteps{
				lang.Stmt("%s = append(%s, %s)", lang.Name(given), lang.Name(given), s),
				set(fl.conv, lang.Name(given)),
			}),
		}
	case flagStringToString:
		return genSteps{
			lang.Stmt("%s := map[string]string{}", decl(given)),
			flagFunc("Func", fl, genSteps{
				lang.Stmt(`%s, %s, %s := %s.Cut(%s, "=")`, decl("k"), decl("v"), decl("ok"),
					w.pkgIdent(stringsPath), s),
				lang.If(lang.Expr("!%s", lang.Name("ok")),
					lang.Stmt("return %s.Errorf(%s, %s)", w.pkgIdent(fmtPath),
						strconv.Quote("%q must be formatted as key=value"), s), nil),
				lang.Stmt("%s[%s] = %s", lang.Name(given), lang.Name("k"), v),
				set(fl.conv, lang.Name(given)),
			}),
		}
	}

	return lang.Fail(fmt.Errorf("partial: no function parses the flag of field %s", fl.field))
}

// flagFunc returns the call of the method define of the flag set f, giving
// the flag fl a function of the argument s that runs body and returns nil.
func flagFunc(define string, fl *flagField, body genStep) genStep {
	return genhelper.Block[genCtx]{
		Declare: func(c genCtx) (genCtx, error) {
			c.Scope().Declare("s")
			return c, nil
		},
		Body: genSteps{body, lang.Stmt("return nil")},
		Wrap: func(c genCtx, body string) (string, error) {
			return lang.Expr("%s.%s(%s, %s, func(%s string) error {\n%s})\n",
				lang.Name("f"), define, flagName(fl), strconv.Quote(fl.usage), lang.Name("s"), body,
			)(c)
		},
	}
}

// hasShorthand reports whether a field of st has a flag with a shorthand.
func (w *methodWriter) hasShorthand(st *types.Struct) (bool, error) {
	for v := range st.Fields() {
		fl, err := w.p.flag(w.n, v, w.p.matchField(w.n, v))
		if err != nil {
			return false, err
		}

		if fl != nil && fl.short != "" {
			return true, nil
		}
	}

	return false, nil
}

// shorthandFunc returns the statements declaring the closure that gives a
// shorthand under the empty prefix and no shorthand under any other. A
// shorthand is one letter that a prefix cannot extend, so two registrations
// of one type under distinct prefixes would collide on it.
//
// The closure is written line by line, as lang.Func would declare its name
// in the scope of the closure instead of the scope of the method.
func shorthandFunc() genSteps {
	return genSteps{
		lang.Stmt("%s := func(%s string) string {", decl("short"), decl("s")),
		lang.If(lang.Expr(`%s != ""`, lang.Name("prefix")), lang.Stmt(`return ""`), nil),
		lang.Stmt("return %s", lang.Name("s")),
		lang.Stmt("}"),
	}
}

// flagName returns the name of the flag fl under the prefix of the method.
func flagName(fl *flagField) genExpr {
	return lang.Expr("%s+%s", lang.Name("prefix"), strconv.Quote(fl.name))
}

// registerFlag returns the statement defining the flag fl on the flag set
// f.
func registerFlag(fl *flagField) genStep {
	k := fl.kind

	var short any = `""`
	if fl.short != "" {
		short = lang.Expr("%s(%s)", lang.Name("short"), strconv.Quote(fl.short))
	}

	return lang.Stmt("%s.%s(%s, %s, %s, %s)", lang.Name("f"), k.define,
		flagName(fl), short, k.zero, strconv.Quote(fl.usage))
}

// readFlag returns the statement setting the field of p of the flag fl when
// fl is set on the flag set f. und spells the package und. fmtIdent spells
// the package fmt.
func readFlag(fl *flagField, und, fmtIdent string) genStep {
	k := fl.kind
	name := flagName(fl)
	fail := lang.If(lang.Expr("%s != nil", lang.Name("err")),
		lang.Stmt("return %s.Errorf(%s, %s, %s)",
			fmtIdent, strconv.Quote("flag --%s: %w"), name, lang.Name("err")), nil)
	lhs := fieldOf("p", fl.field)

	body := genSteps{
		lang.Stmt("%s, %s := %s.%s(%s)",
			decl("v"), decl("err"), lang.Name("f"), k.get, name),
		fail,
	}
	switch {
	case k.text:
		body = append(body,
			lang.Stmt("var %s %s", decl("x"), fl.typ),
			lang.Stmt("%s = %s.UnmarshalText([]byte(%s))",
				lang.Name("err"), lang.Name("x"), lang.Name("v")),
			fail,
			lang.Stmt("%s = %s.Defined(%s)", lhs, und, lang.Name("x")),
		)
	case fl.conv != "":
		body = append(body,
			lang.Stmt("%s = %s.Defined(%s(%s))", lhs, und, fl.conv, lang.Name("v")))
	default:
		body = append(body, lang.Stmt("%s = %s.Defined(%s)", lhs, und, lang.Name("v")))
	}

	return lang.If(lang.Expr("%s.Changed(%s)", lang.Name("f"), name), body, nil)
}

// checkFlags reports two fields of st, the struct of the target n, with one
// flag name or shorthand.
func (p *mapper) checkFlags(n *typegraph.Node, st *types.Struct) error {
	names := map[string]*flagField{}
	shorts := map[string]*flagField{}

	for v := range st.Fields() {
		f, err := p.flag(n, v, p.matchField(n, v))
		if err != nil {
			return err
		}

		if f == nil {
			continue
		}

		for _, c := range []struct {
			what, key string
			seen      map[string]*flagField
		}{
			{"name", f.name, names},
			{"shorthand", f.short, shorts},
		} {
			if c.key == "" {
				continue
			}

			if prev, ok := c.seen[c.key]; ok {
				return fmt.Errorf(
					"%w: %s: %s on field %s.%s.%s: flag %s %q is taken by field %s (%s)",
					ErrDirective,
					f.src.origin(),
					f.src.spelling(),
					n.Id.PackagePath,
					n.Id.TypeName,
					f.field,
					c.what,
					c.key,
					prev.field,
					prev.src.origin(),
				)
			}

			c.seen[c.key] = f
		}
	}

	return nil
}

// renderFlagSet returns FlagSetFile of pkg in dir, declaring
// flagSetNames.
func renderFlagSet(pkg *packages.Package, dir string) (base.Composed, error) {
	sigs := pflagSetSignatures()
	parser := importdecl.NewParser(pkg.Types)
	parser.Reserve(types.Universe.Names()...)
	parser.Reserve(pkg.Types.Scope().Names()...)
	parser.Reserve(flagSetParams...)

	usesTime := opiter.MapsValues(sigs).
		Any(func(sig string) bool { return strings.Contains(sig, "$time.") })

	if usesTime {
		err := parser.Require(
			importdecl.Import{Package: importdecl.Package{Path: "time", Name: "time"}},
		)
		if err != nil {
			return base.Composed{}, err
		}
	}

	m, err := parser.ParseAst(nil)
	if err != nil {
		return base.Composed{}, err
	}

	var pairs []string

	if usesTime {
		ident, ok := m.Ident("time")
		if !ok {
			return base.Composed{}, fmt.Errorf("partial: unknown package %q", "time")
		}

		pairs = append(pairs, "$time.", ident+".")
	}

	replacer := strings.NewReplacer(pairs...)

	body := genSteps{
		flagSetDecl(
			flagSetName,
			docComment("%s is the flag set the RegisterFlags methods of the package\n"+
				"take. *FlagSet of the standard flag package implements it, and so does\n"+
				"*FlagSet of github.com/spf13/pflag.", flagSetName),
			flagSetSignatures(),
			replacer,
		),
		flagSetDecl(
			pflagSetName,
			docComment("%s is the flag set the RegisterPFlags and FromPFlagSet\n"+
				"methods of the package take. *FlagSet of github.com/spf13/pflag\n"+
				"implements it.", pflagSetName),
			sigs,
			replacer,
		),
	}
	gpkg := &genhelper.Package{Imports: m, Path: pkg.PkgPath}

	_, src, err := body.Render(genhelper.NewBaseContext(genhelper.NewScope(), gpkg), nil)
	if err != nil {
		return base.Composed{}, fmt.Errorf("partial: flag set of %s: %w", pkg.PkgPath, err)
	}

	parts, err := filescope.ParseParts(src)
	if err != nil {
		return base.Composed{}, fmt.Errorf("partial: flag set of %s: %w", pkg.PkgPath, err)
	}

	return base.Composed{
		Path:    filepath.Join(dir, base.PackageFile(pkg, FlagSetFile)),
		Package: pkg.Name,
		Imports: m,
		Parts:   parts,
	}, nil
}

// flagSetDecl returns the declaration of the interface name with the methods
// sigs, whose package identifiers replacer spells.
func flagSetDecl(
	name string,
	doc genExpr,
	sigs map[string]string,
	replacer *strings.Replacer,
) genStep {
	body := genSteps{
		lang.Line(doc),
		lang.Stmt("type %s interface {", name),
	}

	body = opiter.MapsSorted(sigs).
		OmitF().
		Map(func(sig string) genStep { return lang.Stmt("%s", replacer.Replace(sig)) }).
		AppendSeq(body)

	return append(body, lang.Stmt("}"))
}

// checkNoFlags reports a flag option on a field of a target of the package
// at pkgPath. The run writes no flag set file, which the methods of such a
// target need.
func (s *selection) checkNoFlags(pkgPath string) error {
	first := opiter.WrapSeq2(s.allFieldOptions()).
		Filter(func(k fieldKey, o FieldOptions) bool { return k.pkgPath == pkgPath && o.Flag != nil }).
		First()

	if first.IsNone() {
		return nil
	}

	k, src := first.Value().K, first.Value().V.flagSrc

	return fmt.Errorf(
		"%w: %s: %s on field %s needs the flag set file, which flag_set turns off",
		ErrOption, src.origin(), src.spelling(), k,
	)
}
