package partial

import (
	"context"
	"path"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/typequery"
	procgopackages "github.com/ngicks/kama/kamalib/proc/gopackages"
	"github.com/ngicks/kama/kamalib/workflow"
)

// settingInstance is an instance of the proc taking the settings of a step.
type settingInstance interface {
	procInstance
	Settings(s map[string]any) error
}

// tolerantFiles loads the packages f holds under load keeping type errors,
// and returns what the proc stages with the setting allow_type_errors set
// to allow.
func tolerantFiles(
	t *testing.T,
	f *overlayfs.Fs,
	load gopackages.Options,
	allow bool,
) ([]base.File, []error, error) {
	t.Helper()

	load.AllowTypeErrors = true

	pkgs, err := gopackages.Load(context.Background(), f, load)
	assert.NilError(t, err)

	_, takes := NewProc().(workflow.SettingTaker)
	assert.Assert(t, takes)

	i, ok := newInstance(t, NewProc()).(settingInstance)
	assert.Assert(t, ok)
	assert.NilError(t, i.Param(ProcParamPartial{}))
	assert.NilError(t, i.Settings(map[string]any{"allow_type_errors": allow}))
	i.In(&procgopackages.Packages{Pkgs: pkgs})
	i.Out(f)

	r := &gentest.RecordReporter{}
	files, err := i.Files(context.Background(), r)

	return files, r.Warnings, err
}

func partialFileOf(t *testing.T, files []base.File) string {
	t.Helper()

	for _, f := range files {
		if strings.HasSuffix(f.Path, "a.kama_partial.go") {
			return string(f.Content)
		}
	}

	t.Fatalf("no partial file in %v", files)

	return ""
}

// TestTypeErrorsStaleRename generates the partial of A, renames its field
// and refers to the old field of the stale partial from hand-written code.
// The tolerant run regenerates the partial with the new field and warns.
func TestTypeErrorsStaleRename(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": "package a\n\n//kama:partial\ntype A struct{ Old int }\n",
	})

	files, _, err := tolerantFiles(t, f, load, false)
	assert.NilError(t, err)

	for _, file := range files {
		assert.NilError(t, f.WriteFormatted(file.Path, file.Content))
	}

	dir := gentest.InlineDir(t)
	assert.NilError(t, f.Write(t.Context(), path.Join(dir, "a/a.go"),
		[]byte("package a\n\n//kama:partial\ntype A struct{ New int }\n")))
	assert.NilError(t, f.Write(t.Context(), path.Join(dir, "a/use.go"),
		[]byte("package a\n\nvar _ = APartial{}.Old\n")))

	_, _, err = tolerantFiles(t, f, load, false)
	assert.ErrorIs(t, err, base.ErrTypeErrors)

	files, warnings, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)

	src := partialFileOf(t, files)
	assert.Assert(t, strings.Contains(src, "New "), src)
	assert.Assert(t, !strings.Contains(src, "Old "), src)
	assert.Assert(t, len(warnings) > 0)
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)
}

// TestTypeErrorsDeletedOutput refers to the partial from hand-written code
// while no generated file exists.
func TestTypeErrorsDeletedOutput(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go":   "package a\n\n//kama:partial\ntype A struct{ N int }\n",
		"a/use.go": "package a\n\nvar _ = APartial{}.N\n",
	})

	files, warnings, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(partialFileOf(t, files), "type APartial struct"))
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)
}

// TestTypeErrorsUnrelated runs on a package whose error lies in code no
// target refers to.
func TestTypeErrorsUnrelated(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": "package a\n\n//kama:partial\ntype A struct{ N int }\n",
		"a/b.go": "package a\n\ntype Broken struct{ X Gone }\n\nvar _ = gone()\n",
	})

	files, _, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(partialFileOf(t, files), "type APartial struct"))
}

// TestTypeErrorsUnresolvedField fails on a field of a target whose type
// does not resolve, in tolerant mode too, naming the field.
func TestTypeErrorsUnresolvedField(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": "package a\n\n//kama:partial\ntype A struct {\n\tN int\n\tX map[string]Missing\n}\n",
	})

	_, _, err := tolerantFiles(t, f, load, true)
	assert.ErrorIs(t, err, typequery.ErrInvalidType)
	assert.ErrorContains(t, err, ".A.X")
	assert.ErrorContains(t, err, "a/a.go:6:2")
}

// TestTypeErrorsUnresolvedAlias fails on a field of a target whose type is
// an alias of a type that does not resolve, naming the field. The same
// aliases resolving generate.
func TestTypeErrorsUnresolvedAlias(t *testing.T) {
	for name, decl := range map[string]string{
		"alias":          "type T = Missing",
		"alias to a map": "type T = map[string]Missing",
	} {
		t.Run(name, func(t *testing.T) {
			src := "package a\n\n//kama:partial\ntype A struct {\n\tN string\n\tX T\n}\n\n"

			f, load := gentest.Stage(t, map[string]string{"a/a.go": src + decl + "\n"})

			_, _, err := tolerantFiles(t, f, load, true)
			assert.ErrorIs(t, err, typequery.ErrInvalidType)
			assert.ErrorContains(t, err, ".A.X")

			fixed := src + strings.ReplaceAll(decl, "Missing", "int") + "\n"
			assert.NilError(
				t,
				f.Write(t.Context(), path.Join(gentest.InlineDir(t), "a/a.go"), []byte(fixed)),
			)

			files, _, err := tolerantFiles(t, f, load, false)
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(partialFileOf(t, files), "type APartial struct"))
		})
	}
}

// TestTypeErrorsInvalidMethods fails on a method partial reads by name
// whose signature does not resolve, naming the method. The same method
// resolving generates.
func TestTypeErrorsInvalidMethods(t *testing.T) {
	sub := "github.com/ngicks/kama/kamalib/generator/partial/testdata/inline/" +
		"TestTypeErrorsInvalidMethods_FieldMask_of_an_implementor/sub"

	for _, tc := range []struct {
		name  string
		files map[string]string
		fixed map[string]string
		// only, when set, is the one directory loaded as a pattern.
		only string
		want string
	}{
		{
			name: "UnmarshalText of a flag",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:partial\ntype A struct {\n" +
					"\t//kama:partial:flag name=\"t\"\n\tT T\n}\n\ntype T int\n\n" +
					"func (*T) UnmarshalText(b Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:partial\ntype A struct {\n" +
					"\t//kama:partial:flag name=\"t\"\n\tT T\n}\n\ntype T int\n\n" +
					"func (*T) UnmarshalText(b []byte) error { return nil }\n",
			},
			want: "method UnmarshalText of",
		},
		{
			name: "FieldMask of an implementor",
			files: map[string]string{
				"a/a.go": "package a\n\nimport \"" + sub + "\"\n\n" +
					"//kama:partial\n//kama:partial:fieldmask\ntype A struct{ V sub.S }\n",
				"sub/sub.go": "package sub\n\ntype S struct{ X int }\n\n" +
					"//kama:generated kama:partial\ntype SPartial struct{}\n\n" +
					"func (SPartial) FieldMask() Missing { return nil }\n",
			},
			fixed: map[string]string{
				"sub/sub.go": "package sub\n\ntype S struct{ X int }\n\n" +
					"//kama:generated kama:partial\ntype SPartial struct{}\n\n" +
					"func (SPartial) FieldMask() []string { return nil }\n",
			},
			only: "a",
			want: "method FieldMask of the partial variant of",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, load := gentest.Stage(t, tc.files)
			if tc.only != "" {
				load.Patterns = []string{"./" + path.Join(gentest.InlineDir(t), tc.only)}
			}

			_, _, err := tolerantFiles(t, f, load, true)
			assert.ErrorIs(t, err, typequery.ErrInvalidType)
			assert.ErrorContains(t, err, tc.want)

			for name, src := range tc.fixed {
				assert.NilError(
					t,
					f.Write(t.Context(), path.Join(gentest.InlineDir(t), name), []byte(src)),
				)
			}

			files, _, err := tolerantFiles(t, f, load, false)
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(partialFileOf(t, files), "type APartial struct"))
		})
	}
}
