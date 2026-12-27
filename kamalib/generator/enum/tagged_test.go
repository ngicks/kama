package enum

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
)

const variantsSrc = `
type Cat struct{}

func (Cat) isPet() {}

type Dog struct{}

func (*Dog) isPet() {}
`

func TestTaggedErrors(t *testing.T) {
	const (
		head   = "//kama:enum tagged, name=Pet, tag=\"k\", "
		pk     = "\ntype pk interface{ isPet() }\n"
		export = "\ntype pk interface{ IsPet() }\n"
	)

	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{
			name: "two methods",
			src:  head + "Cat\ntype pk interface {\n\tisPet()\n\tb()\n}\n",
			want: "exactly one method and embed nothing",
		},
		{
			name: "embedded",
			src:  head + "Cat\ntype pk interface {\n\tfmt.Stringer\n}\n",
			want: "exactly one method and embed nothing",
		},
		{
			name: "result",
			src:  head + "Cat\ntype pk interface {\n\tisPet() int\n}\n",
			want: "has results",
		},
		{
			name: "no interface",
			src:  head + "Cat\ntype pk int\n",
			want: "pk is no interface type",
		},
		{
			name: "not implementing",
			src:  head + "Cat, Other" + pk + "\ntype Other struct{}\n",
			want: "neither Other nor a pointer to it implements the interface",
		},
		{
			name: "std type",
			src:  head + "variant(\"time.Duration\")" + export,
			want: "belongs to no module",
		},
		{
			name: "other module",
			src: head + "\n//kama:enum variant(\"github.com/ngicks/kama/kamaruntime/validator.Error\")" +
				export,
			want: "belongs to the module github.com/ngicks/kama/kamaruntime",
		},
		{
			name: "not loaded",
			src:  head + "variant(\"example.com/x.Y\")" + export,
			want: "the package example.com/x is not loaded",
		},
		{
			name: "other package and unexported method",
			src:  head + "variant(\"time.Duration\")" + pk,
			want: "cannot implement the unexported method isPet",
		},
		{
			name: "duplicate tag",
			src:  head + "Cat=\"a\", Dog=\"a\"" + pk,
			want: `the tag value "a" of Dog is the one of Cat`,
		},
		{
			name: "tag of no string",
			src:  head + "Cat=1" + pk,
			want: "the tag value of Cat is 1",
		},
		{
			name: "empty tag",
			src:  head + "Cat=\"\"" + pk,
			want: "the tag value of Cat is empty",
		},
		{
			name: "missing name",
			src:  "//kama:enum tagged, tag=\"k\", Cat" + pk,
			want: "a tagged enum needs name and tag",
		},
		{
			name: "export",
			src:  "//kama:enum tagged, export, name=Pet, tag=\"k\", Cat" + pk,
			want: "export applies to a const enum",
		},
		{
			name: "variant is an interface",
			src:  head + "pk" + pk,
			want: "pk is an interface",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n\nimport (\n\t\"fmt\"\n\t\"time\"\n\n" +
				"\t\"github.com/ngicks/kama/kamaruntime/validator\"\n)\n\n" +
				"var (\n\t_ fmt.Stringer\n\t_ time.Duration\n\t_ validator.Error\n)\n\n" +
				tc.src + variantsSrc
			f, _, in := stage(t, map[string]string{"p/p.go": src})

			_, _, err := runGen(t, f, in)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestTaggedRerun(t *testing.T) {
	src := "package p\n\n//kama:enum tagged, name=pet, tag=\"kind\", Cat, Dog=\"dog\"\n" +
		"type pk interface{ isPet() }\n" + variantsSrc
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.Equal(t, len(files), 2)

	got := files["p/p.go"]
	assert.Assert(t, strings.Contains(got, "func newPet(v pk) pet {"), got)
	assert.Assert(t, strings.Contains(got, "\tcase *Dog:\n"), got)
	assert.Assert(t, strings.Contains(got, "\"encoding/json/v2\"\n"), got)

	again, warnings := rerun(t, f, opts, files)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.DeepEqual(t, again, files)

	// Without its directive, the file loses its declarations and keeps its
	// imports. The shared file is then stale.
	removed := strings.Replace(again["p/p.go"], "//kama:enum", "// enum", 1)
	stripped, warnings := rerun(t, f, opts, map[string]string{"p/p.go": removed})
	assert.Assert(t, !strings.Contains(stripped["p/p.go"], "kama:generated"), stripped["p/p.go"])
	assert.Equal(t, len(warnings), 1, "%v", warnings)
	assert.ErrorContains(t, warnings[0], "zz_gen.helper.kama_enum.go holds declarations generated")
}

func TestTaggedImports(t *testing.T) {
	for _, tc := range []struct {
		name    string
		imports string
		want    string
	}{
		{
			name: "no import",
			want: "package p\n\nimport (\n\t\"encoding/json/jsontext\"\n\t\"encoding/json/v2\"\n" +
				"\t\"encoding/xml\"\n\t\"github.com/ngicks/kama/kamaruntime/validator\"\n)\n",
		},
		{
			name:    "single import",
			imports: "import \"fmt\"\n\nvar _ fmt.Stringer\n",
			want: "package p\n\nimport \"fmt\"\n\nimport (\n\t\"encoding/json/jsontext\"\n" +
				"\t\"encoding/json/v2\"\n",
		},
		{
			name: "aliases reused and taken names avoided",
			imports: "import (\n\tjt \"encoding/json/jsontext\" // jt\n\t\"fmt\"\n)\n\n" +
				"var (\n\t_ jt.Value\n\t_ fmt.Stringer\n)\n\nvar xml, validator = 1, 2\n",
			want: "import (\n\tjt \"encoding/json/jsontext\" // jt\n\t\"fmt\"\n" +
				"\t\"encoding/json/v2\"\n\txml_2 \"encoding/xml\"\n" +
				"\tvalidator_2 \"github.com/ngicks/kama/kamaruntime/validator\"\n)\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n\n" + tc.imports +
				"\n//kama:enum tagged, name=Pet, tag=\"kind\", Cat\ntype pk interface{ isPet() }\n" +
				variantsSrc
			f, opts, in := stage(
				t,
				map[string]string{"p/p.go": src},
				overlayfs.WithFormatter(gentest.AsIs{}),
			)

			files, _, err := runGen(t, f, in)
			assert.NilError(t, err)

			got := files["p/p.go"]
			assert.Assert(t, strings.Contains(got, tc.want), got)

			// The file compiles with the imports the run added.
			gentest.Write(t, f, absFiles(t, f, files))
			assert.NilError(t, gentest.Build(f, opts))
		})
	}
}

// TestTaggedLocalsAvoidImports stages a file importing the packages the
// declarations use under the names of their locals. A local takes another
// name, so that the declarations still reach the imports.
func TestTaggedLocalsAvoidImports(t *testing.T) {
	src := "package p\n\nimport (\n" +
		"\tdec \"encoding/json/jsontext\"\n\tx \"encoding/json/v2\"\n\te \"encoding/xml\"\n" +
		"\tv \"github.com/ngicks/kama/kamaruntime/validator\"\n)\n\n" +
		"var (\n\t_ dec.Value\n\t_ = x.Marshal\n\t_ e.Name\n\t_ v.Error\n)\n\n" +
		"//kama:enum tagged, name=Pet, tag=\"kind\", Cat, Dog\ntype pk interface{ isPet() }\n" +
		variantsSrc
	f, opts, in := stage(t, map[string]string{"p/p.go": src})

	files, warnings, err := runGen(t, f, in)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	got := files["p/p.go"]
	for _, want := range []string{
		"func (v2 Pet) Validate(stopOnFirstError bool) error {\n",
		"\tswitch x2 := v2.value.(type) {\n",
		"func (v2 *Pet) UnmarshalJSONFrom(dec2 *dec.Decoder) error {\n",
		"\t\t\terr := x.Unmarshal(raw, &x2, dec2.Options())\n",
		"func (v2 Pet) MarshalXML(e2 *e.Encoder, start e.StartElement) error {\n",
		"// Value returns the variant v2 holds, or nil.\n",
	} {
		assert.Assert(t, strings.Contains(got, want), "%q\n%s", want, got)
	}

	gentest.Write(t, f, absFiles(t, f, files))
	assert.NilError(t, gentest.Build(f, opts))
}

// TestSkipFormat runs the generator with Input.SkipFormat on a file whose
// hand-written code gofmt would change, and stages the result.
func TestSkipFormat(t *testing.T) {
	const (
		head = "package p\n\nimport (\n\t\"encoding/json/jsontext\"\n\t\"encoding/json/v2\"\n" +
			"\t\"encoding/xml\"\n\n\t\"github.com/ngicks/kama/kamaruntime/validator\"\n)\n\n" +
			"//kama:enum Red=\"red\", Blue\ntype Color   string"
		middle = "\n\nfunc  use( ) Color {return ColorRed}\n\n" +
			"//kama:enum tagged, name=Pet, tag=\"kind\", Cat, Dog\ntype pk interface{ isPet() }"
		tail = "\n\ntype Cat struct{ }\n\nfunc (Cat) isPet() {}\n\n" +
			"type Dog struct{}\n\nfunc (*Dog)   isPet() {}\n"
	)

	f, opts, in := stage(t, map[string]string{"p/p.go": head + middle + tail})
	in.SkipFormat = true

	env := base.Env{
		Reporter:        &gentest.RecordReporter{},
		Now:             gentest.Now(),
		Registry:        base.DefaultRegistry(),
		Out:             f.FS(),
		AllowTypeErrors: true,
	}
	assert.NilError(t, base.Drive(t.Context(), Generator(), env, in, in.Scope(), f))

	name := path.Join(gentest.InlineDir(t), "p/p.go")
	content, err := fs.ReadFile(f.FS(), name)
	assert.NilError(t, err)

	got := string(content)

	// The run inserts after the type declarations and leaves every byte
	// written by hand as it is.
	assert.Assert(t, strings.HasPrefix(got, head+"\n\n"), got)
	assert.Assert(t, strings.Contains(got, "}"+middle+"\n\n"), got)
	assert.Assert(t, strings.HasSuffix(got, "}"+tail), got)

	// The inserted text is the one genhelper renders.
	for _, want := range []string{
		"func IsColor(v Color) bool {\nreturn v == ColorRed ||\nv == ColorBlue\n}\n",
		"func NewPet(v pk) Pet {\nreturn Pet{value: v}\n}\n",
	} {
		assert.Assert(t, strings.Contains(got, want), "%q\n%s", want, got)
	}

	assert.Assert(t, f.Unformatted(name))
	assert.Assert(
		t,
		!f.Unformatted(path.Join(gentest.InlineDir(t), "p", naming.SharedFile(helperKind))),
	)
	assert.DeepEqual(t, f.UnformattedFiles(), []string{name})

	assert.NilError(t, gentest.Build(f, opts))

	// A run on the output strips the declarations and inserts them again.
	again := load(t, f, opts)
	again.SkipFormat = true

	files, warnings, err := runGen(t, f, again)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)
	assert.Equal(t, files["p/p.go"], got)
}
