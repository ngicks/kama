package partial

import (
	"cmp"
	"errors"
	"fmt"
	"go/types"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/ngicks/opiter"

	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/base/filescope"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/typegraph"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
)

// FlagSetFile is the name of the file declaring the flag set interfaces
// the flag methods of a package take and what these methods call. The generator writes it again on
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
	// flagValueFunc is the function declared in FlagSetFile that reads the
	// value of a flag of the standard flag package.
	flagValueFunc = "partialFlagValue"
	// stringSliceFlag and stringMapFlag are the types declared in FlagSetFile
	// that hold the value of a []string and of a map[string]string flag of
	// the standard flag package, which has no such flags.
	stringSliceFlag = "partialStringSliceFlag"
	stringMapFlag   = "partialStringMapFlag"
)

// flagSetNames are the identifiers declared in FlagSetFile.
var flagSetNames = []string{
	flagSetName, pflagSetName, flagValueFunc, stringSliceFlag, stringMapFlag,
}

// flagMethodNames are the methods a partial type with flag options gets.
var flagMethodNames = []string{"RegisterFlags", "FromFlagSet", "RegisterPFlags", "FromPFlagSet"}

// flagSetLocals are the identifiers the declarations of FlagSetFile declare
// themselves, which import names must not shadow.
var flagSetLocals = []string{
	"name", "shorthand", "value", "usage", "fn", "v", "s", "g", "key", "ok", "x", "out", "T",
}

// flagSetPaths are the packages FlagSetFile imports.
var flagSetPaths = []string{flagPath, fmtPath, mapsPath, slicesPath, stringsPath, timePath}

// flagSetDecls are the declarations of FlagSetFile the methods of a partial
// type call to define and read the flags of the standard flag package,
// spelled as spell takes them.
//
// Get returns a copy, so that partial values read from one flag set share
// neither a slice nor a map with it.
const flagSetDecls = `
// partialFlagValue returns the value v of a flag as a T. It is an error when
// v does not implement flag.Getter or gets a value of another type.
func partialFlagValue[T any](v $flag.Value) (T, error) {
	var x any = v
	if g, ok := v.($flag.Getter); ok {
		x = g.Get()
	}

	out, ok := x.(T)
	if !ok {
		return out, $fmt.Errorf("value has type %T; want %T", x, out)
	}

	return out, nil
}

// partialStringSliceFlag is the flag.Getter of a []string flag. Each
// occurrence of the flag adds one element.
type partialStringSliceFlag []string

func (v *partialStringSliceFlag) String() string {
	if v == nil || *v == nil {
		return ""
	}

	return $fmt.Sprintf("%q", []string(*v))
}

func (v *partialStringSliceFlag) Set(s string) error {
	*v = append(*v, s)
	return nil
}

func (v *partialStringSliceFlag) Get() any { return $slices.Clone([]string(*v)) }

// partialStringMapFlag is the flag.Getter of a map[string]string flag. Each
// occurrence of the flag sets one key=value.
type partialStringMapFlag map[string]string

func (v *partialStringMapFlag) String() string {
	if v == nil || *v == nil {
		return ""
	}

	return $fmt.Sprintf("%q", map[string]string(*v))
}

func (v *partialStringMapFlag) Set(s string) error {
	key, value, ok := $strings.Cut(s, "=")
	if !ok {
		return $fmt.Errorf("%q must be formatted as key=value", s)
	}

	if *v == nil {
		*v = partialStringMapFlag{}
	}

	(*v)[key] = value

	return nil
}

func (v *partialStringMapFlag) Get() any { return $maps.Clone(map[string]string(*v)) }
`

// flagOption is the flag of a field.
type flagOption struct {
	name, short, usage string
	// allowEmpty is the text an occurrence of the flag without a value stands
	// for, or nil when the flag needs one.
	allowEmpty *string
	src        optionSource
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

	if f.AllowEmpty != nil {
		kv["allow_empty"] = *f.AllowEmpty
	}

	return flagFromArgs(kv)
}

func notFlagKey(k string) bool {
	switch k {
	case "name", "short", "usage", "allow_empty":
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
		return flagOption{}, fmt.Errorf(
			"unknown key %q; want name, short, usage or allow_empty",
			k.Value(),
		)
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

	if text, ok := kv["allow_empty"]; ok {
		o.allowEmpty = &text
	}

	return o, nil
}

func invalidFlagRune(r rune) bool {
	return r == '=' || unicode.IsSpace(r) || unicode.IsControl(r)
}

// flagKind is a flag type, and the methods of the flag sets defining and
// reading a flag of it.
type flagKind struct {
	// define and get are methods of pflagSetName.
	define, get string
	// std is the method of flagSetName defining a flag of the type. It is
	// empty for a type the standard flag package has no flags of, which
	// stdVar, a type of FlagSetFile, holds the value of.
	std, stdVar string
	// value spells the flag value type as spell takes it.
	value string
	zero  string
	// text parses the value with UnmarshalText.
	text bool
	// parse spells the call parsing the text %s as spell takes it. It is
	// empty for a type whose text needs none.
	parse string
}

// checkText reports a text that no value of a flag of k parses from, and any
// text for a kind that takes no allow_empty.
func (k flagKind) checkText(text string) error {
	var err error

	switch k {
	// The int and uint of the platform the generated code runs on may be
	// narrower than 64 bits, which only that code can tell.
	case flagInt, flagInt64:
		_, err = strconv.ParseInt(text, 0, 64)
	case flagUint, flagUint64:
		_, err = strconv.ParseUint(text, 0, 64)
	case flagFloat64:
		_, err = strconv.ParseFloat(text, 64)
	case flagDuration:
		_, err = time.ParseDuration(text)
	case flagString, flagText:
	default:
		return fmt.Errorf("allow_empty does not apply to a %s flag", k.value)
	}

	if err != nil {
		return fmt.Errorf("allow_empty %q: %w", text, err)
	}

	return nil
}

var (
	flagString = flagKind{
		define: "StringP",
		get:    "GetString",
		std:    "String",
		value:  "string",
		zero:   `""`,
	}
	flagBool = flagKind{
		define: "BoolP",
		get:    "GetBool",
		std:    "Bool",
		value:  "bool",
		zero:   "false",
	}
	flagInt = flagKind{
		define: "IntP", get: "GetInt", std: "Int", value: "int", zero: "0",
		parse: "$strconv.ParseInt(%s, 0, $strconv.IntSize)",
	}
	flagInt64 = flagKind{
		define: "Int64P",
		get:    "GetInt64",
		std:    "Int64",
		value:  "int64",
		zero:   "0",
		parse:  "$strconv.ParseInt(%s, 0, 64)",
	}
	flagUint = flagKind{
		define: "UintP", get: "GetUint", std: "Uint", value: "uint", zero: "0",
		parse: "$strconv.ParseUint(%s, 0, $strconv.IntSize)",
	}
	flagUint64 = flagKind{
		define: "Uint64P",
		get:    "GetUint64",
		std:    "Uint64",
		value:  "uint64",
		zero:   "0",
		parse:  "$strconv.ParseUint(%s, 0, 64)",
	}
	flagFloat64 = flagKind{
		define: "Float64P",
		get:    "GetFloat64",
		std:    "Float64",
		value:  "float64",
		zero:   "0",
		parse:  "$strconv.ParseFloat(%s, 64)",
	}
	flagDuration = flagKind{
		define: "DurationP",
		get:    "GetDuration",
		std:    "Duration",
		value:  "$time.Duration",
		zero:   "0",
		parse:  "$time.ParseDuration(%s)",
	}
	flagStringSlice = flagKind{
		define: "StringSliceP", get: "GetStringSlice", stdVar: stringSliceFlag,
		value: "[]string", zero: "nil",
	}
	flagStringToString = flagKind{
		define: "StringToStringP", get: "GetStringToString", stdVar: stringMapFlag,
		value: "map[string]string", zero: "nil",
	}
	flagText = flagKind{
		define: "StringP", get: "GetString", std: "String", value: "string", zero: `""`,
		text: true,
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

// flagSetSignatures returns the methods of flagSetName, keyed by name: the
// methods every flag kind calls, with the signatures of the methods of
// *flag.FlagSet.
func flagSetSignatures() map[string]string {
	out := map[string]string{
		"BoolFunc": "BoolFunc(name, usage string, fn func(string) error)",
		"Var":      "Var(value $flag.Value, name string, usage string)",
		"Visit":    "Visit(fn func(*$flag.Flag))",
	}

	for _, k := range flagKinds {
		if k.std != "" {
			out[k.std] = fmt.Sprintf(
				"%s(name string, value %s, usage string) *%s", k.std, k.value, k.value,
			)
		}
	}

	return out
}

// pflagSetSignatures returns the methods of pflagSetName, keyed by name: the
// methods every flag kind calls, with the signatures of the methods of
// *pflag.FlagSet.
func pflagSetSignatures() map[string]string {
	out := map[string]string{
		"BoolFuncP": "BoolFuncP(name, shorthand string, usage string, fn func(string) error)",
		"Changed":   "Changed(name string) bool",
	}
	for _, k := range flagKinds {
		out[k.define] = fmt.Sprintf(
			"%s(name, shorthand string, value %s, usage string) *%s", k.define, k.value, k.value,
		)
		out[k.get] = fmt.Sprintf("%s(name string) (%s, error)", k.get, k.value)
	}

	return out
}

// spell returns text with each $path. replaced by the identifier ident gives
// the package at path, one of supportPaths.
func spell(text string, ident func(path string) (string, error)) genExpr {
	return func(genCtx) (string, error) {
		for _, path := range supportPaths {
			mark := "$" + path + "."
			if !strings.Contains(text, mark) {
				continue
			}

			id, err := ident(path)
			if err != nil {
				return "", err
			}

			text = strings.ReplaceAll(text, mark, id+".")
		}

		return text, nil
	}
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

	if f.allowEmpty != nil {
		if err := f.kind.checkText(*f.allowEmpty); err != nil {
			return nil, bad("%w", err)
		}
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
// field order. step takes the flag of the field, and returns nil for a field
// that gets no step.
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

		if fl == nil {
			continue
		}

		if s := step(fl); s != nil {
			out = append(out, s)
		}
	}

	return out, nil
}

// flagMethods writes RegisterFlags, FromFlagSet, RegisterPFlags and
// FromPFlagSet for the fields of st with a flag option. It writes nothing
// when there are none.
func (w *methodWriter) flagMethods(st *types.Struct) error {
	register, err := w.flagSteps(st, w.registerFlag)
	if err != nil {
		return err
	}

	if len(register) == 0 {
		return nil
	}

	for _, name := range flagSetNames {
		w.p.refs[name] = true
	}

	bound, left, err := w.allowEmptyDocs(st)
	if err != nil {
		return err
	}

	err = w.function(
		docComment("RegisterFlags defines on %s a flag for each field of %s with a flag\n"+
			"option. The name of a flag is %s followed by the name of its option.\n"+
			"The flags have no shorthand. Every flag defaults to the zero value;\n"+
			"FromFlagSet reads the flags back after %s is parsed. A flag of a slice\n"+
			"takes one element each time it is given, and a flag of a map takes one\n"+
			"key=value.%s",
			lang.Name("f"), lang.Name("p"), lang.Name("prefix"), lang.Name("f"), bound),
		lang.Expr("func (%s *%s) RegisterFlags(%s %s, %s string)",
			decl("p"), w.recv, decl("f"), flagSetName, decl("prefix")),
		register,
	)
	if err != nil {
		return err
	}

	read, err := w.flagSteps(st, w.readFlag)
	if err != nil {
		return err
	}

	if len(read) > 0 {
		flagIdent := w.pkgIdent(flagPath)
		read = slices.Concat(genSteps{
			lang.Stmt("%s := map[string]%s.Value{}", decl("given"), flagIdent),
			lang.Stmt("%s.Visit(func(%s *%s.Flag) { %s[%s.Name] = %s.Value })",
				lang.Name("f"), decl("fl"), flagIdent,
				lang.Name("given"), lang.Name("fl"), lang.Name("fl")),
		}, read)
	}

	err = w.function(
		docComment("FromFlagSet sets each field of %s with a flag option to the value of\n"+
			"its flag when the flag was set on %s. %s is the prefix RegisterFlags\n"+
			"took. Other fields are left as they are, so merging %s onto another\n"+
			"partial value keeps the fields of the flags not set.%s",
			lang.Name("p"), lang.Name("f"), lang.Name("prefix"), lang.Name("p"), left),
		lang.Expr("func (%s *%s) FromFlagSet(%s %s, %s string) error",
			decl("p"), w.recv, decl("f"), flagSetName, decl("prefix")),
		read,
		lang.Stmt("return nil"),
	)
	if err != nil {
		return err
	}

	return w.pflagMethods(st)
}

// pflagMethods writes RegisterPFlags and FromPFlagSet for the fields of st
// with a flag option.
func (w *methodWriter) pflagMethods(st *types.Struct) error {
	register, err := w.flagSteps(st, w.registerPFlag)
	if err != nil {
		return err
	}

	bound, left, err := w.allowEmptyDocs(st)
	if err != nil {
		return err
	}

	short, err := w.anyFlag(st, func(fl *flagField) bool { return fl.short != "" })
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
			"to the zero value; FromPFlagSet reads the flags back after %s is parsed.%s",
			lang.Name("f"), lang.Name("p"), lang.Name("prefix"), lang.Name("prefix"),
			lang.Name("f"), bound),
		lang.Expr("func (%s *%s) RegisterPFlags(%s %s, %s string)",
			decl("p"), w.recv, decl("f"), pflagSetName, decl("prefix")),
		register,
	)
	if err != nil {
		return err
	}

	read, err := w.flagSteps(st, w.readPFlag)
	if err != nil {
		return err
	}

	return w.function(
		docComment("FromPFlagSet sets each field of %s with a flag option to the value of\n"+
			"its flag when the flag was set on %s. %s is the prefix RegisterPFlags\n"+
			"took. Other fields are left as they are, so merging %s onto another\n"+
			"partial value keeps the fields of the flags not set.%s",
			lang.Name("p"), lang.Name("f"), lang.Name("prefix"), lang.Name("p"), left),
		lang.Expr("func (%s *%s) FromPFlagSet(%s %s, %s string) error",
			decl("p"), w.recv, decl("f"), pflagSetName, decl("prefix")),
		read,
		lang.Stmt("return nil"),
	)
}

// allowEmptyDocs returns what the doc comments of the methods defining the
// flags of st and of those reading them back tell about the flags with
// allow_empty. Both are empty when st has none.
func (w *methodWriter) allowEmptyDocs(st *types.Struct) (bound, left genExpr, err error) {
	allows, err := w.anyFlag(st, func(fl *flagField) bool { return fl.allowEmpty != nil })
	if err != nil {
		return nil, nil, err
	}

	if !allows {
		return lang.Expr(""), lang.Expr(""), nil
	}

	bound = lang.Expr("\n\n"+
		"A flag whose option has allow_empty may be given without a value.\n"+
		"Parsing %s sets its field of %s.", lang.Name("f"), lang.Name("p"))
	left = lang.Expr("\n\n"+
		"It does not set the fields of the flags with allow_empty, which are set\n"+
		"while %s is parsed.", lang.Name("f"))

	return bound, left, nil
}

// anyFlag reports whether has holds for the flag of a field of st.
func (w *methodWriter) anyFlag(st *types.Struct, has func(fl *flagField) bool) (bool, error) {
	for v := range st.Fields() {
		fl, err := w.p.flag(w.n, v, w.p.matchField(w.n, v))
		if err != nil {
			return false, err
		}

		if fl != nil && has(fl) {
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

// registerFlag returns the statement defining the flag fl on the flag set f
// of the standard flag package.
func (w *methodWriter) registerFlag(fl *flagField) genStep {
	if fl.allowEmpty != nil {
		return w.bindFlag(fl, lang.Expr("%s.BoolFunc(%s, %s", lang.Name("f"),
			flagName(fl), strconv.Quote(fl.usage)))
	}

	if fl.kind.stdVar != "" {
		return lang.Stmt("%s.Var(new(%s), %s, %s)", lang.Name("f"), fl.kind.stdVar,
			flagName(fl), strconv.Quote(fl.usage))
	}

	return lang.Stmt("%s.%s(%s, %s, %s)", lang.Name("f"), fl.kind.std,
		flagName(fl), fl.kind.zero, strconv.Quote(fl.usage))
}

// registerPFlag returns the statement defining the flag fl on the flag set
// f of pflag.
func (w *methodWriter) registerPFlag(fl *flagField) genStep {
	k := fl.kind

	var short any = `""`
	if fl.short != "" {
		short = lang.Expr("%s(%s)", lang.Name("short"), strconv.Quote(fl.short))
	}

	if fl.allowEmpty != nil {
		return w.bindFlag(fl, lang.Expr("%s.BoolFuncP(%s, %s, %s", lang.Name("f"),
			flagName(fl), short, strconv.Quote(fl.usage)))
	}

	return lang.Stmt("%s.%s(%s, %s, %s, %s)", lang.Name("f"), k.define,
		flagName(fl), short, k.zero, strconv.Quote(fl.usage))
}

// bindFlag returns the statement completing call, which defines the flag fl
// with allow_empty and lacks its last argument, with a function setting the
// field of p. A flag set cannot read such a flag back, so the function sets
// the field while the flag set is parsed.
//
// The flag sets pass the text true for a flag given without a value, so the
// function takes true for no value.
func (w *methodWriter) bindFlag(fl *flagField, call genExpr) genStep {
	k, text := fl.kind, lang.Name("text")
	fail := lang.If(lang.Expr("%s != nil", lang.Name("err")),
		lang.Stmt("return %s", lang.Name("err")), nil)
	body := genSteps{
		lang.If(lang.Expr(`%s == "true"`, text),
			lang.Stmt("%s = %s", text, strconv.Quote(*fl.allowEmpty)), nil),
	}

	if k.parse == "" {
		body = append(body, w.setField(fl, fl.conv, text, fail))
	} else {
		conv := fl.conv
		if k == flagInt || k == flagUint {
			// strconv gives the 64-bit type for either.
			conv = cmp.Or(conv, k.value)
		}

		parse := func(c genCtx) (string, error) {
			return spell(fmt.Sprintf(k.parse, c.Scope().Use("text")), w.p.ident)(c)
		}
		body = append(body,
			lang.Stmt("%s, %s := %s", decl("v"), decl("err"), parse),
			fail,
			w.setField(fl, conv, lang.Name("v"), fail),
		)
	}

	return genhelper.Block[genCtx]{
		Declare: func(c genCtx) (genCtx, error) {
			c.Scope().Declare("text")
			return c, nil
		},
		Body: append(body, lang.Stmt("return nil")),
		Wrap: func(c genCtx, body string) (string, error) {
			return lang.Expr("%s, func(%s string) error {\n%s})\n", call, text, body)(c)
		},
	}
}

// readFlag returns the statement setting the field of p of the flag fl when
// given, the values of the flags set, holds its value. It returns nil for a
// flag bindFlag defines.
func (w *methodWriter) readFlag(fl *flagField) genStep {
	if fl.allowEmpty != nil {
		return nil
	}

	value := lang.Expr("%s[%s]", lang.Name("given"), flagName(fl))

	return lang.If(lang.Expr("%s != nil", value),
		w.setFromFlag(fl, "-", lang.Expr("%s[%s](%s)",
			flagValueFunc, spell(fl.kind.value, w.p.ident), value)),
		nil)
}

// readPFlag returns the statement setting the field of p of the flag fl when
// fl is set on the flag set f of pflag. It returns nil for a flag bindFlag
// defines.
func (w *methodWriter) readPFlag(fl *flagField) genStep {
	if fl.allowEmpty != nil {
		return nil
	}

	name := flagName(fl)

	return lang.If(lang.Expr("%s.Changed(%s)", lang.Name("f"), name),
		w.setFromFlag(fl, "--", lang.Expr("%s.%s(%s)", lang.Name("f"), fl.kind.get, name)),
		nil)
}

// setFromFlag returns the statements setting the field of p of the flag fl
// to what read, a call returning the value of the flag and an error, gives.
// An error names the flag after dashes.
func (w *methodWriter) setFromFlag(fl *flagField, dashes string, read genExpr) genSteps {
	fail := lang.If(lang.Expr("%s != nil", lang.Name("err")),
		lang.Stmt("return %s.Errorf(%s, %s, %s)", w.pkgIdent(fmtPath),
			strconv.Quote("flag "+dashes+"%s: %w"), flagName(fl), lang.Name("err")), nil)

	return genSteps{
		lang.Stmt("%s, %s := %s", decl("v"), decl("err"), read),
		fail,
		w.setField(fl, fl.conv, lang.Name("v"), fail),
	}
}

// setField returns the statements setting the field of p of the flag fl to
// value, a value of the kind of fl. A text value is unmarshaled, and fail
// follows the assignment of its error to err. Another value converts to
// conv, or is taken as it is when conv is empty.
func (w *methodWriter) setField(fl *flagField, conv string, value genExpr, fail genStep) genSteps {
	set := func(value genExpr) genStep {
		return lang.Stmt("%s = %s.Defined(%s)",
			fieldOf("p", fl.field), w.pkgIdent(typequery.UndPath), value)
	}

	switch {
	case fl.kind.text:
		return genSteps{
			lang.Stmt("var %s %s", decl("x"), fl.typ),
			lang.Stmt("%s %s.UnmarshalText([]byte(%s))",
				genExpr(assignErr), lang.Name("x"), value),
			fail,
			set(lang.Name("x")),
		}
	case conv != "":
		return genSteps{set(lang.Expr("%s(%s)", conv, value))}
	}

	return genSteps{set(value)}
}

// assignErr spells the left side of an assignment to err, which it declares
// unless a scope around it does.
func assignErr(c genCtx) (string, error) {
	name, declared := c.Scope().LookupOrDeclare("err")
	if declared {
		return name + " :=", nil
	}

	return name + " =", nil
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
	scope, err := filescope.New(pkg, flagSetLocals, flagSetPaths)
	if err != nil {
		return base.Composed{}, err
	}

	ident := func(path string) (string, error) {
		id, ok := scope.Ident(path)
		if !ok {
			return "", fmt.Errorf("partial: unknown package %q", path)
		}

		return id, nil
	}

	src, err := lang.Render(
		scope.FuncContext(nil),
		flagSetDecl(
			flagSetName,
			docComment("%s is the flag set the RegisterFlags and FromFlagSet methods\n"+
				"of the package take. *FlagSet of the standard flag package implements\n"+
				"it.", flagSetName),
			flagSetSignatures(),
			ident,
		),
		flagSetDecl(
			pflagSetName,
			docComment("%s is the flag set the RegisterPFlags and FromPFlagSet\n"+
				"methods of the package take. *FlagSet of github.com/spf13/pflag\n"+
				"implements it.", pflagSetName),
			pflagSetSignatures(),
			ident,
		),
		lang.Line(spell(flagSetDecls, ident)),
	)
	if err != nil {
		return base.Composed{}, fmt.Errorf("partial: flag set of %s: %w", pkg.PkgPath, err)
	}

	parts, err := filescope.ParseParts([]byte(src))
	if err != nil {
		return base.Composed{}, fmt.Errorf("partial: flag set of %s: %w", pkg.PkgPath, err)
	}

	return base.Composed{
		Path:    filepath.Join(dir, base.PackageFile(pkg, FlagSetFile)),
		Package: pkg.Name,
		Imports: scope.Imports,
		Parts:   parts,
	}, nil
}

// flagSetDecl returns the declaration of the interface name with the methods
// sigs, whose packages ident identifies.
func flagSetDecl(
	name string,
	doc genExpr,
	sigs map[string]string,
	ident func(path string) (string, error),
) genStep {
	body := genSteps{
		lang.Line(doc),
		lang.Stmt("type %s interface {", name),
	}

	body = opiter.MapsSorted(sigs).
		OmitF().
		Map(func(sig string) genStep { return lang.Line(spell(sig, ident)) }).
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
