package partial

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/option/und"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/genopt"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
)

// parseFlag decodes args as the args of //kama:partial:flag.
func parseFlag(args string) (flagOption, error) {
	items, err := expr.Parse(args)
	if err != nil {
		return flagOption{}, err
	}

	return flagFromItems(items)
}

func TestParseFlag(t *testing.T) {
	o, err := parseFlag(`name="dry-run", short="d", usage="do \"nothing\""`)
	assert.NilError(t, err)
	assert.Equal(t, o.name, "dry-run")
	assert.Equal(t, o.short, "d")
	assert.Equal(t, o.usage, `do "nothing"`)

	assert.Assert(t, o.allowEmpty == nil)

	for _, text := range []string{"auto", ""} {
		o, err := parseFlag(`name="color", allow_empty="` + text + `"`)
		assert.NilError(t, err)
		assert.Assert(t, o.allowEmpty != nil)
		assert.Equal(t, *o.allowEmpty, text)
	}

	for args, want := range map[string]string{
		`name="a", allow_empty`:   `arg allow_empty at 1:11; want name="<text>"`,
		`name="a", allow_empty=1`: "want a string",
		"":                        "name is required",
		"name":                    `arg name at 1:1; want name="<text>"`,
		`short="a"`:               "name is required",
		`name="a", prefix="x"`:    `unknown key "prefix"`,
		`name="-a"`:               "leading -",
		`name="a=b"`:              "no =",
		`name="a\u00a0b"`:         `name "a\u00a0b"`,
		`name="a\u0085b"`:         `name "a\u0085b"`,
		`name="a\u009fb"`:         `name "a\u009fb"`,
		`name="a", short="ab"`:    `short "ab"`,
		`name="a", short=""`:      `short ""`,
		`name="a", short="-"`:     `short "-"`,
		`name="a", short="é"`:     "ASCII",
		`name="a", name="b"`:      "keyword arg name repeated",
		`name="a", usage="x`:      "unexpected newline in string",
		"name=a":                  `name=a; want a string, as in name="a"`,
		"name=1":                  `name=1; want a string, as in name="1"`,
		`name=["a"]`:              `want name="<text>"`,
		`name="a" or "b"`:         `want name="<text>"`,
		`name=f("a")`:             `want name="<text>"`,
	} {
		_, err := parseFlag(args)
		assert.ErrorContains(t, err, want, args)
	}
}

func TestFlagErrors(t *testing.T) {
	const head = "package x\n\n"

	cases := []struct {
		name     string
		src      string
		is       error
		contains []string
	}{
		{
			name: "missing name",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag short=\"a\"\n\tB int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "_missing_name.A.B", "name is required"},
		},
		{
			name: "unknown key",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", x=\"1\"\n\tB int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A.B", `unknown key "x"`},
		},
		{
			name: "name on two lines",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB int //kama:partial:flag name=\"c\"\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", `duplicate name "name"`, "A.B"},
		},
		{
			name: "old spelling",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=b short=s usage=\"the b\"\n\tB int\n}\n",
			is: genopt.ErrDirective,
			contains: []string{
				"x.go:5:2", "//kama:partial:flag", `as in name="b", short="s", usage="the b"`,
			},
		},
		{
			name: "bare value",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\t//kama:partial:flag short=s\n\tB int\n}\n",
			is: ErrDirective,
			contains: []string{
				"x.go:5:2",
				"A.B",
				`arg at 2:1: short=s; want a string, as in short="s"`,
			},
		},
		{
			name:     "on a type",
			src:      head + "//kama:partial\n//kama:partial:flag name=\"a\"\ntype A struct{}\n",
			is:       ErrDirective,
			contains: []string{"x.go:4:1", "struct fields only"},
		},
		{
			name: "on a type without partial variant",
			src: head + "//kama:partial\ntype A struct{}\n\n" +
				"type B struct {\n\t//kama:partial:flag name=\"c\"\n\tC int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:7:2", "_partial_variant.B.C", "B has no partial variant"},
		},
		{
			name: "duplicate name",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"n\"\n\tB int\n\t//kama:partial:flag name=\"n\"\n\tC int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:7:2", "A.C", `flag name "n"`, "field B (", "x.go:5:2"},
		},
		{
			name: "duplicate short",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", short=\"s\"\n\tB int\n" +
				"\t//kama:partial:flag name=\"c\", short=\"s\"\n\tC int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:7:2", `flag shorthand "s"`, "field B ("},
		},
		{
			name: "unsupported type",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB []int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "_unsupported_type.A.B", "unsupported type []int"},
		},
		{
			name: "unsupported int32",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB int32\n}\n",
			is:       ErrDirective,
			contains: []string{"unsupported type int32"},
		},
		{
			name: "allow_empty on bool",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"true\"\n\tB bool\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A.B", "allow_empty does not apply to a bool flag"},
		},
		{
			name: "allow_empty on slice",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"\"\n\tB []string\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "allow_empty does not apply to a []string flag"},
		},
		{
			name: "allow_empty on map",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"k=v\"\n\tB map[string]string\n}\n",
			is: ErrDirective,
			contains: []string{
				"x.go:5:2",
				"allow_empty does not apply to a map[string]string flag",
			},
		},
		{
			name: "allow_empty not an int",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"\"\n\tB int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A.B", `allow_empty "": `, "invalid syntax"},
		},
		{
			name: "allow_empty not a uint64",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"-1\"\n\tB *uint64\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", `allow_empty "-1": `, "invalid syntax"},
		},
		{
			name: "allow_empty not a float",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"x\"\n\tB float64\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", `allow_empty "x": `, "invalid syntax"},
		},
		{
			name: "allow_empty not a duration",
			src: head + "import \"time\"\n\n//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\", allow_empty=\"1\"\n\tB time.Duration\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:7:2", `allow_empty "1": `, "missing unit"},
		},
		{
			name: "nested partial",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB B\n}\n\n" +
				"type B struct{ I int }\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A.B", "nested partial"},
		},
		{
			name: "embedded partial",
			src: head + "//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n\tB\n}\n\n" +
				"type B struct{ I int }\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "nested partial"},
		},
		{
			name: "pointer to option",
			src: head + "import \"github.com/ngicks/option/opt\"\n\n" +
				"//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB *opt.Option[int]\n}\n",
			is:       ErrDirective,
			contains: []string{"unsupported type"},
		},
		{
			name: "elastic",
			src: head + "import \"github.com/ngicks/option/elastic\"\n\n" +
				"//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n" +
				"\tB elastic.Elastic[int]\n}\n",
			is: ErrDirective,
			contains: []string{
				"x.go:7:2",
				"A.B",
				"unsupported type github.com/ngicks/option/elastic.Elastic[int]",
			},
		},
		{
			name: "blank field",
			src: head + "//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n\t_ int\n" +
				"\tC int\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A._", "a blank field cannot be set"},
		},
		{
			name: "unknown member fallback",
			src: head + "//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n" +
				"\tB map[string]any `json:\",embed\"`\n}\n",
			is:       ErrDirective,
			contains: []string{"x.go:5:2", "A.B", "a field catching unknown members cannot be set"},
		},
		{
			name: "field named like a flag method",
			src: head + "//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n\tB int\n" +
				"\tRegisterFlags int\n}\n",
			is:       ErrConflict,
			contains: []string{"method RegisterFlags"},
		},
		{
			name: "field named like a pflag method",
			src: head + "//kama:partial\ntype A struct {\n\t//kama:partial:flag name=\"b\"\n\tB int\n" +
				"\tFromPFlagSet int\n}\n",
			is:       ErrConflict,
			contains: []string{"method FromPFlagSet"},
		},
		{
			name: "flag value type declared",
			src: head + "//kama:partial\ntype A struct {\n\tB int\n}\n\n" +
				"type partialStringMapFlag int\n",
			is:       ErrConflict,
			contains: []string{"x.go:8:6", "partialStringMapFlag"},
		},
		{
			name: "flag set declared",
			src: head + "//kama:partial\ntype A struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB int\n}\n\n" +
				"type PartialFlagSet int\n",
			is:       ErrConflict,
			contains: []string{"x.go:9:6", "PartialFlagSet"},
		},
		{
			name:     "flag set declared without flags",
			src:      head + "//kama:partial\ntype A struct {\n\tB int\n}\n\ntype PartialFlagSet int\n",
			is:       ErrConflict,
			contains: []string{"x.go:8:6", "PartialFlagSet"},
		},
		{
			name:     "pflag set declared",
			src:      head + "//kama:partial\ntype A struct {\n\tB int\n}\n\ntype PartialPFlagSet int\n",
			is:       ErrConflict,
			contains: []string{"x.go:8:6", "PartialPFlagSet"},
		},
		{
			name: "type parameter named like the pflag set",
			src: head + "//kama:partial\ntype A[PartialPFlagSet any] struct {\n" +
				"\t//kama:partial:flag name=\"b\"\n\tB int\n\tV PartialPFlagSet\n}\n",
			is:       ErrConflict,
			contains: []string{"x.go:4:8", "type parameter PartialPFlagSet shadows"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := generate(t, map[string]string{"x.go": c.src}, testRun{})
			assert.ErrorIs(t, err, c.is)

			for _, s := range c.contains {
				assert.ErrorContains(t, err, s)
			}
		})
	}
}

func TestFlagSetFile(t *testing.T) {
	files := generated(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct{ B int }\n",
	})
	assert.DeepEqual(t, slices.Sorted(maps.Keys(files)), []string{
		"a.kama_partial.go", FlagSetFile,
	})
	assert.Assert(t, !strings.Contains(files["a.kama_partial.go"], "RegisterFlags"))
	unflagged := files[FlagSetFile]

	files = generated(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"b\"\n\tB string\n\tC int\n}\n",
	})
	assert.DeepEqual(t, slices.Sorted(maps.Keys(files)), []string{
		"a.kama_partial.go", FlagSetFile,
	})
	src := files[FlagSetFile]
	assert.Equal(t, src, unflagged)
	assert.Assert(
		t,
		strings.HasPrefix(src, testHeader+"\n\npackage x\n\nimport (\n\t\"flag\"\n"),
		src,
	)
	assert.Assert(
		t,
		strings.Contains(src, "\n//kama:generated kama:partial\ntype PartialFlagSet interface {\n"+
			"\tBool(name string, value bool, usage string) *bool\n"+
			"\tBoolFunc(name, usage string, fn func(string) error)\n"+
			"\tDuration(name string, value time.Duration, usage string) *time.Duration\n"),
		src,
	)
	assert.Assert(
		t,
		strings.Contains(src, "\n//kama:generated kama:partial\ntype PartialPFlagSet interface {\n"+
			"\tBoolFuncP(name, shorthand string, usage string, fn func(string) error)\n"+
			"\tBoolP(name, shorthand string, value bool, usage string) *bool\n"+
			"\tChanged(name string) bool\n"+
			"\tDurationP(name, shorthand string, value time.Duration, usage string) *time.Duration\n"),
		src,
	)

	for _, sigs := range []map[string]string{flagSetSignatures(), pflagSetSignatures()} {
		for name := range sigs {
			assert.Assert(t, strings.Contains(src, "\t"+name+"("), name)
		}
	}

	for _, name := range flagSetNames {
		declared := strings.Contains(src, "\n//kama:generated kama:partial\ntype "+name+" ") ||
			strings.Contains(src, "\n//kama:generated kama:partial\nfunc "+name+"[")
		assert.Assert(t, declared, name)
	}

	fs := funcs(t, files["a.kama_partial.go"])
	assert.Equal(
		t,
		fs["APartial.RegisterFlags"],
		"func (p *APartial) RegisterFlags(f PartialFlagSet, prefix string) {\n"+
			"\tf.String(prefix+\"b\", \"\", \"\")\n}",
	)
	assert.Equal(
		t,
		fs["APartial.FromFlagSet"],
		"func (p *APartial) FromFlagSet(f PartialFlagSet, prefix string) error {\n"+
			"\tgiven := map[string]flag.Value{}\n"+
			"\tf.Visit(func(fl *flag.Flag) { given[fl.Name] = fl.Value })\n"+
			"\tif given[prefix+\"b\"] != nil {\n"+
			"\t\tv, err := partialFlagValue[string](given[prefix+\"b\"])\n"+
			"\t\tif err != nil {\n"+
			"\t\t\treturn fmt.Errorf(\"flag -%s: %w\", prefix+\"b\", err)\n"+
			"\t\t}\n"+
			"\t\tp.B = und.Defined(v)\n"+
			"\t}\n"+
			"\treturn nil\n}",
	)
	assert.Equal(
		t,
		fs["APartial.RegisterPFlags"],
		"func (p *APartial) RegisterPFlags(f PartialPFlagSet, prefix string) {\n"+
			"\tf.StringP(prefix+\"b\", \"\", \"\", \"\")\n}",
	)
	assert.Assert(
		t,
		!strings.Contains(fs["APartial.FromPFlagSet"], `"c"`),
		fs["APartial.FromPFlagSet"],
	)
}

// TestFlagAllowEmpty binds a flag with allow_empty to the field, and reads
// nothing back when every flag has it.
func TestFlagAllowEmpty(t *testing.T) {
	files := generated(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"b\", allow_empty=\"3\", usage=\"the b\"\n\tB int\n}\n",
	})

	const body = "\t\tif text == \"true\" {\n" +
		"\t\t\ttext = \"3\"\n" +
		"\t\t}\n" +
		"\t\tv, err := strconv.ParseInt(text, 0, strconv.IntSize)\n" +
		"\t\tif err != nil {\n" +
		"\t\t\treturn err\n" +
		"\t\t}\n" +
		"\t\tp.B = und.Defined(int(v))\n" +
		"\t\treturn nil\n" +
		"\t})\n}"

	fs := funcs(t, files["a.kama_partial.go"])
	assert.Equal(
		t,
		fs["APartial.RegisterFlags"],
		"func (p *APartial) RegisterFlags(f PartialFlagSet, prefix string) {\n"+
			"\tf.BoolFunc(prefix+\"b\", \"the b\", func(text string) error {\n"+body,
	)
	assert.Equal(
		t,
		fs["APartial.RegisterPFlags"],
		"func (p *APartial) RegisterPFlags(f PartialPFlagSet, prefix string) {\n"+
			"\tf.BoolFuncP(prefix+\"b\", \"\", \"the b\", func(text string) error {\n"+body,
	)
	assert.Equal(
		t,
		fs["APartial.FromFlagSet"],
		"func (p *APartial) FromFlagSet(f PartialFlagSet, prefix string) error {\n\treturn nil\n}",
	)
	assert.Equal(
		t,
		fs["APartial.FromPFlagSet"],
		"func (p *APartial) FromPFlagSet(f PartialPFlagSet, prefix string) error {\n\treturn nil\n}",
	)
}

func TestFlagShorthandPrefix(t *testing.T) {
	files := generated(t, map[string]string{
		"a.go": "package x\n\nvar prefix, short, s int\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"b\", short=\"b\"\n\tB string\n" +
			"\t//kama:partial:flag name=\"c\"\n\tC int\n}\n",
	})

	fs := funcs(t, files["a.kama_partial.go"])
	assert.Equal(
		t,
		fs["APartial.RegisterPFlags"],
		"func (p *APartial) RegisterPFlags(f PartialPFlagSet, prefix2 string) {\n"+
			"\tshort2 := func(s2 string) string {\n"+
			"\t\tif prefix2 != \"\" {\n"+
			"\t\t\treturn \"\"\n"+
			"\t\t}\n"+
			"\t\treturn s2\n"+
			"\t}\n"+
			"\tf.StringP(prefix2+\"b\", short2(\"b\"), \"\", \"\")\n"+
			"\tf.IntP(prefix2+\"c\", \"\", 0, \"\")\n}",
	)
	assert.Assert(
		t,
		strings.HasPrefix(fs["APartial.FromPFlagSet"],
			"func (p *APartial) FromPFlagSet(f PartialPFlagSet, prefix2 string) error {\n"+
				"\tif f.Changed(prefix2 + \"b\") {\n"+
				"\t\tv, err := f.GetString(prefix2 + \"b\")\n"+
				"\t\tif err != nil {\n"+
				"\t\t\treturn fmt.Errorf(\"flag --%s: %w\", prefix2+\"b\", err)\n"),
		fs["APartial.FromPFlagSet"],
	)
}

// TestFlagMethodsBuild builds flags of every type next to package-level
// declarations and type parameters named like the locals and the imports of
// the flag methods.
func TestFlagMethodsBuild(t *testing.T) {
	const fields = `
	//kama:partial:flag name="str"
	Str string
	//kama:partial:flag name="bool"
	Bool bool
	//kama:partial:flag name="int"
	Int int
	//kama:partial:flag name="uint"
	Uint uint
	//kama:partial:flag name="float"
	Float float64
	//kama:partial:flag name="wait"
	Wait sub.Wait
	//kama:partial:flag name="slice"
	Slice []string
	//kama:partial:flag name="map"
	Map map[string]string
	//kama:partial:flag name="named-int"
	NamedInt sub.Int
	//kama:partial:flag name="named-map"
	NamedMap sub.Map
	//kama:partial:flag name="text"
	Text sub.Text
	//kama:partial:flag name="empty-int", allow_empty="1"
	EmptyInt sub.Int
	//kama:partial:flag name="empty-wait", allow_empty="1s"
	EmptyWait sub.Wait
	//kama:partial:flag name="empty-text", allow_empty="", short="e"
	EmptyText sub.Text
`

	head := "import \"" + modulePath(t) + "/sub\"\n"
	files := map[string]string{
		"a.go": "package x\n\n" + head + `
var (
	flag, strconv, maps, slices, strings, time, fmt, und           int
	text, s, v, g, key, value, err, ok, x, out, T, f, fl, p, prefix, given int
)

//kama:partial
type A struct {` + fields + "}\n",
		"y/y.go": "package y\n\n" + head + `
//kama:partial
type A[
	flag, strconv, strings, time, fmt, und, text, s, v, err, x, f, fl, p, prefix, given any,
] struct {
	V given
` + fields + "}\n",
		// The alias gives the duration flag a file that does not import time.
		"sub/sub.go": `package sub

import "time"

type (
	Wait = time.Duration
	Int  int
	Text int
)

//kama:partial ignore
type Map map[string]string

func (t *Text) UnmarshalText(b []byte) error { *t = Text(len(b)); return nil }
`,
	}
	assert.NilError(t, generateAndBuild(t, files))

	src := generated(t, files)["a.kama_partial.go"]
	assert.Assert(t, strings.Contains(src, ".Duration](given2["), src)
}

// TestFlagMethodsRegenerated drops a generated method the generator no
// longer writes.
func TestFlagMethodsRegenerated(t *testing.T) {
	src := map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"b\"\n\tB string\n}\n",
	}
	want := generated(t, src)
	src[FlagSetFile] = want[FlagSetFile]
	src["a.kama_partial.go"] = want["a.kama_partial.go"] +
		"\n//kama:generated kama:partial\n" +
		"func (p *APartial) BindFlags(f PartialFlagSet, prefix string) {}\n"
	assert.DeepEqual(t, generated(t, src), want)
}

// TestFlagSetFileBuildVariant generates without the build tag of a file
// whose partial type has a duration flag; the flag set must keep the
// methods that file calls.
func TestFlagSetFileBuildVariant(t *testing.T) {
	files := map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct{ B int }\n",
		"b.go": "//go:build kamavariant\n\npackage x\n\nimport \"time\"\n\n" +
			"//kama:partial\ntype B struct {\n" +
			"\t//kama:partial:flag name=\"wait\"\n\tWait time.Duration\n}\n",
	}
	out := generated(t, files)
	_, ok := out["b.kama_partial.go"]
	assert.Assert(t, !ok)

	src := out[FlagSetFile]
	assert.Assert(t, strings.Contains(src, "\tDurationP("), src)
	assert.Assert(t, strings.Contains(src, "\tGetDuration("), src)
	assert.Assert(t, strings.Contains(src, "\tDuration("), src)
}

func TestFlagSetFileConflict(t *testing.T) {
	_, err := generate(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"b\"\n\tB string\n}\n",
		FlagSetFile: "package x\n\nfunc stray() {}\n",
	}, testRun{})
	assert.ErrorIs(t, err, ErrConflict)
	assert.ErrorContains(t, err, FlagSetFile+" holds a declaration")
}

// TestFlagSetMarkedVar takes a package-level variable named like the flag
// set as generated when it carries the marker, as any marked declaration.
func TestFlagSetMarkedVar(t *testing.T) {
	// The marked variable makes a.go look like a stale generated file, which
	// only warns.
	f, pkgs := gentest.LoadFs(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct{ B int }\n\n" +
			"// PartialFlagSet is stale.\n//\n//kama:generated kama:partial\nvar PartialFlagSet int\n",
	})
	_, _, err := runGenerate(t, f, pkgs, testRun{})
	assert.NilError(t, err)

	_, err = generate(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct{ B int }\n\nvar PartialFlagSet int\n",
	}, testRun{})
	assert.ErrorIs(t, err, ErrConflict)
	assert.ErrorContains(t, err, "PartialFlagSet is already declared for the flag set")
}

// TestFlagSetOmitted leaves the flag set file out on request, and rejects
// a flag option then, since its methods take the flag set.
func TestFlagSetOmitted(t *testing.T) {
	files := generatedWith(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct{ N int }\n",
	}, testRun{OmitFlagSet: true})
	assert.DeepEqual(t, slices.Sorted(maps.Keys(files)), []string{"a.kama_partial.go"})

	_, err := generate(t, map[string]string{
		"a.go": "package x\n\n//kama:partial\ntype A struct {\n" +
			"\t//kama:partial:flag name=\"n\"\n\tN int\n}\n",
	}, testRun{OmitFlagSet: true})
	assert.ErrorIs(t, err, ErrOption)
	assert.ErrorContains(t, err, "TestFlagSetOmitted.A.N")
	assert.ErrorContains(t, err, "flag_set")
}

// TestProcParamDefaults merges the param of a spec onto DefaultProcParam: a
// key left out takes its default, and a key that is set wins, false too.
func TestProcParamDefaults(t *testing.T) {
	opts := paramOptions(t, ProcParamPartial{})
	assert.Equal(t, opts.Merge, MergeOverwrite)
	assert.Equal(t, opts.MergeNested, MergeNestedRecursive)
	assert.Assert(t, !opts.OmitFlagSet)
	assert.Assert(t, DefaultProcParam().ToValue().OptionFile.IsNone())

	opts = paramOptions(t, ProcParamPartial{
		MergeStrategy: und.Defined("append"),
		FlagSet:       und.Defined(false),
	})
	assert.Equal(t, opts.Merge, MergeAppend)
	assert.Equal(t, opts.MergeNested, MergeNestedRecursive)
	assert.Assert(t, opts.OmitFlagSet)
}

// TestProcParamFlagSetFromSpec decodes the param of a spec as the workflow
// does: flag_set left out keeps the flag set file, and false leaves it out.
func TestProcParamFlagSetFromSpec(t *testing.T) {
	for param, omit := range map[string]bool{
		`{}`:                 false,
		`{"flag_set":true}`:  false,
		`{"flag_set":false}`: true,
	} {
		var p ProcParamPartial
		assert.NilError(t, json.Unmarshal([]byte(param), &p), param)

		assert.Equal(t, paramOptions(t, p).OmitFlagSet, omit, param)
	}
}
