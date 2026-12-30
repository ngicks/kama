package enum

import (
	"errors"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngicks/opiter"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
)

// stage writes files into an overlay opened with opts byte for byte, so
// that a file need not be formatted, and loads their packages.
func stage(
	t *testing.T,
	files map[string]string,
	opts ...overlayfs.Option,
) (*overlayfs.Fs, gopackages.Options, Input) {
	t.Helper()

	f, loadOpts := gentest.Stage(t, files, opts...)

	for name, src := range files {
		assert.NilError(t, f.WriteFormatted(path.Join(gentest.InlineDir(t), name), []byte(src)))
	}

	return f, loadOpts, load(t, f, loadOpts)
}

func load(t *testing.T, f *overlayfs.Fs, opts gopackages.Options) Input {
	t.Helper()

	opts.AllowTypeErrors = true

	pkgs, err := gopackages.Load(t.Context(), f, opts)
	assert.NilError(t, err)

	return Input{Pkgs: base.SourcePackages(pkgs), Root: f.Root()}
}

// runGen runs Generator on in, allowing type errors, and returns the files
// it yields keyed by their path relative to the inline directory of t.
func runGen(t *testing.T, f *overlayfs.Fs, in Input) (map[string]string, []error, error) {
	t.Helper()

	r := &gentest.RecordReporter{}
	env := base.Env{
		Reporter:        r,
		Now:             gentest.Now(),
		Registry:        base.DefaultRegistry(),
		Out:             f.FS(),
		AllowTypeErrors: true,
	}

	plan, err := base.Prepare(t.Context(), Generator(), env, in, in.Scope(), f)
	if err != nil {
		return nil, r.Warnings, err
	}

	out := map[string]string{}

	for _, file := range plan.Files {
		rel, err := filepath.Rel(gentest.InlineDir(t), file.Path)
		assert.NilError(t, err)

		out[filepath.ToSlash(rel)] = string(file.Content)
	}

	warnings := withoutTypeErrors(r.Warnings)

	return out, append(warnings, plan.Stale...), nil
}

// withoutTypeErrors drops the warning about type errors, which every test
// staging code that refers to constants not generated yet gets.
func withoutTypeErrors(ws []error) []error {
	return opiter.SlicesValues(ws).
		Filter(func(w error) bool { return !errors.Is(w, base.ErrTypeErrors) }).
		CollectSlice()
}

// absFiles returns files, keyed by their path relative to the inline
// directory of t, as files under the root of f.
func absFiles(t *testing.T, f *overlayfs.Fs, files map[string]string) []base.File {
	t.Helper()

	var out []base.File

	for name, src := range files {
		out = append(out, base.File{
			Path:    filepath.Join(f.Root(), gentest.InlineDir(t), filepath.FromSlash(name)),
			Content: []byte(src),
		})
	}

	return out
}

// rerun writes files, the output of a run, into f and runs Generator on
// the packages loaded again.
func rerun(
	t *testing.T,
	f *overlayfs.Fs,
	opts gopackages.Options,
	files map[string]string,
) (map[string]string, []error) {
	t.Helper()

	for name, src := range files {
		assert.NilError(t, f.WriteFormatted(path.Join(gentest.InlineDir(t), name), []byte(src)))
	}

	out, warnings, err := runGen(t, f, load(t, f, opts))
	assert.NilError(t, err)

	return out, warnings
}

func TestConstValues(t *testing.T) {
	src := `package p

//kama:enum Red="red", Green, Blue="b\"lue"
type Color string

//kama:enum One=1, Two=0x2, Neg=-3, Big=One
type Num int

//kama:enum Yes=True, No=False
type Flag bool

func use() Color { return ColorGreen }
`
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	want := `package p

//kama:enum Red="red", Green, Blue="b\"lue"
type Color string

//kama:generated kama:enum
const (
	ColorRed   Color = "red"
	ColorGreen Color = "Green"
	ColorBlue  Color = "b\"lue"
)

// IsColor reports whether v is one of the constants of Color.
//
//kama:generated kama:enum
func IsColor(v Color) bool {
	return v == ColorRed ||
		v == ColorGreen ||
		v == ColorBlue
}

//kama:enum One=1, Two=0x2, Neg=-3, Big=One
type Num int

//kama:generated kama:enum
const (
	NumOne Num = 1
	NumTwo Num = 0x2
	NumNeg Num = -3
	NumBig Num = One
)

// IsNum reports whether v is one of the constants of Num.
//
//kama:generated kama:enum
func IsNum(v Num) bool {
	return v == NumOne ||
		v == NumTwo ||
		v == NumNeg ||
		v == NumBig
}

//kama:enum Yes=True, No=False
type Flag bool

//kama:generated kama:enum
const (
	FlagYes Flag = true
	FlagNo  Flag = false
)

// IsFlag reports whether v is one of the constants of Flag.
//
//kama:generated kama:enum
func IsFlag(v Flag) bool {
	return v == FlagYes ||
		v == FlagNo
}

func use() Color { return ColorGreen }
`
	assert.Equal(t, files["p/p.go"], want)

	again, warnings := rerun(t, f, opts, files)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.Equal(t, again["p/p.go"], want)
}

func TestConstOmittedValueNeedsString(t *testing.T) {
	f, _, in := stage(
		t,
		map[string]string{"p/p.go": "package p\n\n//kama:enum A=1, B\ntype N int\n"},
	)

	_, _, err := runGen(t, f, in)
	assert.ErrorIs(t, err, ErrConst)
	assert.ErrorContains(t, err, "p.go:3:18: B omits its value")
}

func TestConstOnInterface(t *testing.T) {
	f, _, in := stage(t, map[string]string{
		"p/p.go": "package p\n\n//kama:enum A=1\ntype I interface{ m() }\n",
	})

	_, _, err := runGen(t, f, in)
	assert.ErrorIs(t, err, ErrConst)
	assert.ErrorContains(t, err, "I is an interface")
}

func TestConstExport(t *testing.T) {
	src := "package p\n\n" +
		"//kama:enum export, A\ntype color string\n\n" +
		"//kama:enum export=False, A\ntype shade string\n\n" +
		"//kama:enum export, A=1\ntype _hidden int\n"
	f, _, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 1, "%v", warnings)
	assert.ErrorIs(t, warnings[0], ErrExport)
	assert.ErrorContains(t, warnings[0], "p.go:9:1: the first letter of _hidden has no upper case")

	got := files["p/p.go"]
	assert.Assert(t, strings.Contains(got, "\tColorA color = \"A\"\n"), got)
	assert.Assert(t, strings.Contains(got, "\tshadeA shade = \"A\"\n"), got)
	assert.Assert(t, strings.Contains(got, "\t_hiddenA _hidden = 1\n"), got)
	assert.Assert(t, strings.Contains(got, "func IsColor(v color) bool {\n"), got)
	assert.Assert(t, strings.Contains(got, "func isShade(v shade) bool {\n"), got)
	assert.Assert(t, strings.Contains(got, "func is_hidden(v _hidden) bool {\n"), got)
}

func TestConstIsName(t *testing.T) {
	src := "package p\n\n" +
		"//kama:enum A\ntype Color string\n\n" +
		"//kama:enum A\ntype shade string\n\n" +
		"//kama:enum export, A\ntype level string\n\n" +
		"//kama:enum A=1\ntype _hidden int\n\n" +
		"var (\n\t_ = IsColor\n\t_ = isShade\n\t_ = IsLevel\n\t_ = is_hidden\n)\n"
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	got := gentest.Funcs(t, files["p/p.go"])
	assert.DeepEqual(
		t,
		opiter.MapsSorted(got).
			OmitL().
			CollectSlice(),
		[]string{"IsColor", "IsLevel", "isShade", "is_hidden"},
	)

	// The names refer to the funcs, so the package compiles.
	gentest.Write(t, f, absFiles(t, f, files))
	assert.NilError(t, gentest.Build(f, opts))
}

func TestConstSharedValue(t *testing.T) {
	src := "package p\n\n//kama:enum A=1, B=1\ntype T int\n"
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	want := `package p

//kama:enum A=1, B=1
type T int

//kama:generated kama:enum
const (
	TA T = 1
	TB T = 1
)

// IsT reports whether v is one of the constants of T.
//
//kama:generated kama:enum
func IsT(v T) bool {
	return v == TA ||
		v == TB
}
`
	assert.Equal(t, files["p/p.go"], want)

	// A switch over TA and TB would list the value 1 twice and not compile.
	gentest.Write(t, f, absFiles(t, f, files))
	assert.NilError(t, gentest.Build(f, opts))
}

// TestConstParamAvoidsNames stages constants whose names a parameter
// would take on the first run, before the package declares them.
func TestConstParamAvoidsNames(t *testing.T) {
	src := "package p\n\n//kama:enum variant(\"2\", 1), variant(\"3\", 2)\ntype v int\n"
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	want := "func isV(v4 v) bool {\n\treturn v4 == v2 ||\n\t\tv4 == v3\n}\n"
	assert.Assert(t, strings.Contains(files["p/p.go"], want), files["p/p.go"])

	again, warnings := rerun(t, f, opts, files)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.DeepEqual(t, again, files)
}

func TestConstGroupedType(t *testing.T) {
	src := `package p

type (
	//kama:enum A
	First string
	Other int // trailing
	//kama:enum B
	Second string
)

const Keep = 1
`
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, _, err := runGen(t, f, in)
	assert.NilError(t, err)

	want := `package p

type (
	//kama:enum A
	First string
	Other int // trailing
	//kama:enum B
	Second string
)

//kama:generated kama:enum
const (
	FirstA First = "A"
)

// IsFirst reports whether v is one of the constants of First.
//
//kama:generated kama:enum
func IsFirst(v First) bool {
	return v == FirstA
}

//kama:generated kama:enum
const (
	SecondB Second = "B"
)

// IsSecond reports whether v is one of the constants of Second.
//
//kama:generated kama:enum
func IsSecond(v Second) bool {
	return v == SecondB
}

const Keep = 1
`
	assert.Equal(t, files["p/p.go"], want)

	again, _ := rerun(t, f, opts, files)
	assert.Equal(t, again["p/p.go"], want)
}

func TestConstRegenerate(t *testing.T) {
	src := `package p

//kama:enum A, C
type T string // trailing

// Doc of a stale block.
//
//kama:generated kama:enum
const (
	TA T = "A"
	TB T = "B"
)

//kama:generated kama:enum
const TOld T = "old"

// IsT is stale.
//
//kama:generated kama:enum
func IsT(v T) bool {
	return v == TA ||
		v == TB
}

// Keep is written by hand.
const Keep = 1
`
	f, _, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	want := `package p

//kama:enum A, C
type T string // trailing

//kama:generated kama:enum
const (
	TA T = "A"
	TC T = "C"
)

// IsT reports whether v is one of the constants of T.
//
//kama:generated kama:enum
func IsT(v T) bool {
	return v == TA ||
		v == TC
}

// Keep is written by hand.
const Keep = 1
`
	assert.Equal(t, files["p/p.go"], want)
}

func TestConstRemovedDirective(t *testing.T) {
	src := `package p

type T string

//kama:generated kama:enum
const (
	TA T = "A"
)

// IsT reports whether v is one of the constants of T.
//
//kama:generated kama:enum
func IsT(v T) bool {
	return v == TA
}
`
	f, _, in := stage(t, map[string]string{"p/p.go": src, "p/other.go": "package p\n"})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.DeepEqual(t, files, map[string]string{"p/p.go": "package p\n\ntype T string\n"})
}

func TestUnchangedFileYielded(t *testing.T) {
	src := "package p\n\n//kama:enum A\ntype T string\n\n//kama:generated kama:enum\n" +
		"const (\n\tTA T = \"A\"\n)\n\n" +
		"// IsT reports whether v is one of the constants of T.\n//\n//kama:generated kama:enum\n" +
		"func IsT(v T) bool {\n\treturn v == TA\n}\n"
	f, _, in := stage(t, map[string]string{"p/p.go": src})

	// The run yields the file it leaves as it is, so that the stale check
	// does not warn about it.
	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.DeepEqual(t, files, map[string]string{"p/p.go": src})
}

func TestConstDirectiveLines(t *testing.T) {
	src := "package p\n\n" +
		"// T is a type.\n//\n//kama:enum A,\n" +
		"//kama:enum variant(\"None\", \"none\"), variant(\"export\")\n" +
		"type T string\n"
	f, _, in := stage(t, map[string]string{"p/p.go": src})

	files, _, err := runGen(t, f, in)
	assert.NilError(t, err)

	got := files["p/p.go"]
	assert.Assert(t, strings.Contains(got, "\tTA      T = \"A\"\n"), got)
	assert.Assert(t, strings.Contains(got, "\tTNone   T = \"none\"\n"), got)
	assert.Assert(t, strings.Contains(got, "\tTexport T = \"export\"\n"), got)
}

func TestDirectiveErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "repeated option across lines",
			src:  "//kama:enum export, A\n//kama:enum export\ntype T string\n",
			want: "p.go:4:13: option export is given at",
		},
		{
			name: "repeated variant",
			src:  "//kama:enum A, B, variant(\"A\")\ntype T string\n",
			want: "p.go:3:19: variant A is given at",
		},
		{
			name: "unknown call",
			src:  "//kama:enum A, other(1)\ntype T string\n",
			want: "other() is unknown",
		},
		{
			name: "name without tagged",
			src:  "//kama:enum A, name=X\ntype T string\n",
			want: "name and tag apply to a tagged enum",
		},
		{
			name: "no variant",
			src:  "//kama:enum export\ntype T string\n",
			want: "names no variant",
		},
		{
			name: "syntax",
			src:  "//kama:enum A=\ntype T string\n",
			want: "p.go:3:1: expr:",
		},
		{
			name: "null value",
			src:  "//kama:enum A=None\ntype T string\n",
			want: "the value of A is None",
		},
		{
			name: "not an identifier",
			src:  "//kama:enum variant(\"a-b\")\ntype T string\n",
			want: `"Ta-b" is no Go identifier`,
		},
		{
			name: "on a function",
			src:  "//kama:enum A\nfunc F() {}\n",
			want: "documents no type declared at the top level",
		},
		{
			name: "on a group",
			src:  "//kama:enum A\ntype (\n\tA string\n\tB string\n)\n",
			want: "documents a group of 2 types",
		},
		{
			name: "alias",
			src:  "//kama:enum A\ntype T = string\n",
			want: "T is an alias",
		},
		{
			name: "generic",
			src:  "//kama:enum A\ntype T[X any] string\n",
			want: "T is generic",
		},
		{
			name: "declared by hand",
			src:  "//kama:enum A\ntype T string\n\nconst TA T = \"A\"\n",
			want: "TA declared by hand",
		},
		{
			name: "func declared by hand",
			src:  "//kama:enum A\ntype T string\n\nfunc IsT(T) bool { return true }\n",
			want: "IsT declared by hand",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, in := stage(t, map[string]string{"p/p.go": "package p\n\n" + tc.src})

			_, _, err := runGen(t, f, in)
			assert.Assert(t, errors.Is(err, ErrDirective) || errors.Is(err, ErrConst), "%v", err)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}
