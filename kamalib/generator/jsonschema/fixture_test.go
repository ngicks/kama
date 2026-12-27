package jsonschema

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/opiter"
	"github.com/ngicks/option/und"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/validator"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	procpackages "github.com/ngicks/kama/kamalib/proc/gopackages"
	"github.com/ngicks/kama/kamalib/workflow"
)

// fixtures are the directories under internal/fixture. Each holds a
// package naming its schema file, schema.json or kama_jsonschema.json, the
// spec.yaml generating from it and the files the
// generators produce: the file of this generator, named after the
// directory, which is also the package name, and the files of the
// validator generator.
var fixtures = []string{
	"object", "nullable", "recursive", "oneof", "anyof", "allof",
	"prefilter", "nullablecycle", "multikind", "nullableenum", "nullableroot", "productcycle",
	"oneofoverlap", "nestedunion", "validation", "rootscalar", "rawroot", "subschema",
	"typedkeywords", "resources", "remote", "dynamicref", "nullraw", "edgecases", "decodecost",
	"stream", "decoding", "wiretypes", "hooks", "nullunion",
}

// fixtureRemotes are the remotes param of the fixtures whose spec.yaml
// gives one.
var fixtureRemotes = map[string][]Remote{
	"remote": {{Uri: "https://example.com/schemas/", Dir: "schemas"}},
}

func TestFixtureSpecBuild(t *testing.T) {
	gentest.BuildSpecs(
		t,
		opiter.SlicesValues(append(slices.Clone(fixtures), "documents")).
			Map(fixtureDir).
			CollectSlice()...,
	)
}

// validateInstance is the instance of validate.generate.
type validateInstance interface {
	Param(p validator.ProcParamPartial) error
	In(pkgs *procpackages.Packages)
	Out(f *overlayfs.Fs)
	Run(ctx context.Context, r workflow.Reporter) error
}

// TestFixtureUpToDate runs the steps of each spec.yaml, the proc over the
// packages loaded before it and then validate.generate over the packages
// loaded with its output, and compares
// the files they produce, as the merged view holds them after Run, with the
// files on disk. Run stages only a file that changed beyond the generated:
// line, so a staged file differs from disk and fails the comparison.
func TestFixtureUpToDate(t *testing.T) {
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir := fixtureDir(name)

			f, err := overlayfs.New(dir)
			assert.NilError(t, err)

			defer f.Close()

			load := gopackages.Options{Patterns: []string{"./..."}}

			// The first load of each spec.yaml allows type errors.
			pkgs, err := gopackages.Load(
				ctx,
				f,
				gopackages.Options{Patterns: load.Patterns, AllowTypeErrors: true},
			)
			assert.NilError(t, err)

			i := newInstance(t, gentest.Now())

			var param ProcParamPartial
			if remotes, ok := fixtureRemotes[name]; ok {
				param.Remotes = und.Defined(remotes)
			}

			assert.NilError(t, i.Param(param))
			i.In(&procpackages.Packages{Pkgs: pkgs})
			i.Out(f)

			r := &gentest.RecordReporter{}
			assert.NilError(t, i.Run(ctx, r))
			assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

			pkgs, err = gopackages.Load(ctx, f, load)
			assert.NilError(t, err)

			inst, err := validator.NewProc().Instantiate(ctx, false)
			assert.NilError(t, err)

			v, ok := inst.(validateInstance)
			assert.Assert(t, ok, "%T", inst)
			assert.NilError(t, v.Param(validator.ProcParamPartial{}))
			v.In(&procpackages.Packages{Pkgs: pkgs})
			v.Out(f)
			assert.NilError(t, v.Run(ctx, r))
			assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

			produced := generatedFiles(t, f.FS())
			assert.Assert(t, slices.Contains(produced, name+".kama_jsonschema.go"), "%v", produced)

			onDisk := generatedFiles(t, os.DirFS(dir))
			assert.DeepEqual(t, produced, onDisk)

			for _, file := range produced {
				got, err := fs.ReadFile(f.FS(), file)
				assert.NilError(t, err)
				want, err := os.ReadFile(filepath.Join(dir, file))
				assert.NilError(t, err)
				assert.Equal(t, string(got), string(want), "run go generate ./%s", dir)
			}

			// Load fails on any package error, so this checks the output
			// compiles.
			assert.NilError(t, gentest.Build(f, load))
		})
	}
}

// TestFixtureDocuments runs the steps of the spec.yaml of the fixture
// documents as TestFixtureUpToDate does. The fixture generates the
// documents of its directory tree schemas into the packages of the same
// tree under gen, which holds no Go file written by hand, and the load
// after the proc takes them up through ./....
func TestFixtureDocuments(t *testing.T) {
	ctx := context.Background()
	dir := fixtureDir("documents")

	f, err := overlayfs.New(dir)
	assert.NilError(t, err)

	defer f.Close()

	load := gopackages.Options{Patterns: []string{"./..."}}

	pkgs, err := gopackages.Load(
		ctx,
		f,
		gopackages.Options{Patterns: load.Patterns, AllowTypeErrors: true},
	)
	assert.NilError(t, err)

	i := newInstance(t, gentest.Now())
	assert.NilError(t, i.Param(documentsParam(DocumentSet{
		Files:  Globs{"schemas/**/*.json"},
		OutDir: "gen",
		Uri:    "https://example.com/schemas/",
	})))
	i.In(&procpackages.Packages{Pkgs: pkgs})
	i.Out(f)

	r := &gentest.RecordReporter{}
	assert.NilError(t, i.Run(ctx, r))
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	pkgs, err = gopackages.Load(ctx, f, load)
	assert.NilError(t, err)

	inst, err := validator.NewProc().Instantiate(ctx, false)
	assert.NilError(t, err)

	v, ok := inst.(validateInstance)
	assert.Assert(t, ok, "%T", inst)
	assert.NilError(t, v.Param(validator.ProcParamPartial{}))
	v.In(&procpackages.Packages{Pkgs: pkgs})
	v.Out(f)
	assert.NilError(t, v.Run(ctx, r))
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	sub := func(fsys fs.FS) fs.FS {
		s, err := fs.Sub(fsys, "gen")
		assert.NilError(t, err)

		return s
	}

	produced := generatedTree(t, sub(f.FS()))
	assert.DeepEqual(t, produced, []string{
		"company.kama_jsonschema.go",
		"company.kama_jsonschema.kama_validate.go",
		"money.kama_jsonschema.go",
		"money.kama_jsonschema.kama_validate.go",
		"note.kama_jsonschema.go",
		"note.kama_jsonschema.kama_validate.go",
		"order.kama_jsonschema.go",
		"order.kama_jsonschema.kama_validate.go",
		"party.kama_jsonschema.go",
		"party.kama_jsonschema.kama_validate.go",
		"v1/item.kama_jsonschema.go",
		"v1/item.kama_jsonschema.kama_validate.go",
		"v1/zz_gen.helper.kama_jsonschema.go",
		"v1/zz_gen.helper.kama_validate.go",
		"v2/item.kama_jsonschema.go",
		"v2/item.kama_jsonschema.kama_validate.go",
		"v2/zz_gen.helper.kama_jsonschema.go",
		"zz_gen.helper.kama_jsonschema.go",
		"zz_gen.helper.kama_validate.go",
	})
	assert.DeepEqual(t, produced, generatedTree(t, sub(os.DirFS(dir))))

	for _, file := range produced {
		got, err := fs.ReadFile(f.FS(), path.Join("gen", file))
		assert.NilError(t, err)
		want, err := os.ReadFile(filepath.Join(dir, "gen", file))
		assert.NilError(t, err)
		assert.Equal(t, string(got), string(want), "run go generate ./%s", dir)
	}

	assert.NilError(t, gentest.Build(f, load))
}

// generatedFiles returns the names of the files of fsys, a fixture
// directory, that a generator of kama writes, sorted.
func generatedFiles(t *testing.T, fsys fs.FS) []string {
	t.Helper()

	entries, err := fs.ReadDir(fsys, ".")
	assert.NilError(t, err)

	return opiter.SlicesValues(entries).
		Map(fs.DirEntry.Name).
		Filter(func(n string) bool { return strings.Contains(n, ".kama_") }).
		Collect(slices.Sorted)
}

// generatedTree returns the paths of the files under fsys, a fixture
// directory, that a generator of kama writes, sorted.
func generatedTree(t *testing.T, fsys fs.FS) []string {
	t.Helper()

	var out []string

	assert.NilError(t, fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), ".kama_") {
			out = append(out, p)
		}

		return err
	}))

	slices.Sort(out)

	return out
}

func fixtureDir(name string) string { return filepath.Join("internal", "fixture", name) }
