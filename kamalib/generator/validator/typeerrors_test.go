package validator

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
	procpackages "github.com/ngicks/kama/kamalib/proc/gopackages"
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
	i.In(&procpackages.Packages{Pkgs: pkgs})
	i.Out(f)

	r := &gentest.RecordReporter{}
	files, err := i.Files(context.Background(), r)

	return files, r.Warnings, err
}

func validateFileOf(t *testing.T, files []base.File) string {
	t.Helper()

	for _, f := range files {
		if strings.HasSuffix(f.Path, "/a.kama_validate.go") {
			return string(f.Content)
		}
	}

	t.Fatalf("no validate file in %v", files)

	return ""
}

const ruled = "package a\n\n//kama:validate hook=False\n" +
	"type A struct {\n\t//kama:validate length(ge=1)\n\t%s string\n}\n"

// TestTypeErrorsStaleRename generates the validator of A, renames its field
// and calls the stale method from hand-written code. The tolerant run
// regenerates the method with the new field and warns.
func TestTypeErrorsStaleRename(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": strings.Replace(ruled, "%s", "Old", 1),
	})

	files, _, err := tolerantFiles(t, f, load, false)
	assert.NilError(t, err)

	for _, file := range files {
		assert.NilError(t, f.WriteFormatted(file.Path, file.Content))
	}

	dir := gentest.InlineDir(t)
	assert.NilError(t, f.Write(t.Context(), path.Join(dir, "a/a.go"),
		[]byte(strings.Replace(ruled, "%s", "New", 1))))
	assert.NilError(t, f.Write(t.Context(), path.Join(dir, "a/use.go"),
		[]byte("package a\n\nvar _ = A{}.Validate()\n")))

	_, _, err = tolerantFiles(t, f, load, false)
	assert.ErrorIs(t, err, base.ErrTypeErrors)

	files, warnings, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)

	src := validateFileOf(t, files)
	assert.Assert(t, strings.Contains(src, ".New"), src)
	assert.Assert(t, !strings.Contains(src, ".Old"), src)
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)
}

// TestTypeErrorsDeletedOutput calls the generated method from hand-written
// code while no generated file exists.
func TestTypeErrorsDeletedOutput(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go":   strings.Replace(ruled, "%s", "N", 1),
		"a/use.go": "package a\n\nvar _ = A{}.Validate()\n",
	})

	files, warnings, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(validateFileOf(t, files), ") Validate("))
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)
}

// TestTypeErrorsUnrelated runs on a package whose error lies in code no
// target refers to.
func TestTypeErrorsUnrelated(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": strings.Replace(ruled, "%s", "N", 1),
		"a/b.go": "package a\n\ntype Broken struct{ X Gone }\n\nvar _ = gone()\n",
	})

	files, _, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(validateFileOf(t, files), "Validate"))
}

// TestTypeErrorsUnresolvedField fails on a field of a target whose type
// does not resolve, in tolerant mode too, naming the field.
func TestTypeErrorsUnresolvedField(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": "package a\n\n//kama:validate\ntype A struct {\n\tN string\n\tX []Missing\n}\n",
	})

	_, _, err := tolerantFiles(t, f, load, true)
	assert.ErrorIs(t, err, typequery.ErrInvalidType)
	assert.ErrorContains(t, err, ".A.X")
}

// TestTypeErrorsInvalidReads fails on a type the generator reads outside
// the fields of its targets whose type information holds a hole, in
// tolerant mode, naming the type and the method. The same package without
// the hole generates.
func TestTypeErrorsInvalidReads(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		// fixed is the same package without the hole.
		fixed map[string]string
		// only, when set, is the one directory loaded as a pattern. Its
		// imports load as dependencies.
		only string
		want []string
	}{
		{
			name: "Validate of a held type",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ B B }\n\n" +
					"type B struct{ N string }\n\nfunc (B) Validate(x Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ B B }\n\n" +
					"type B struct{ N string }\n\nfunc (B) Validate() error { return nil }\n",
			},
			want: []string{"method Validate of", ".B"},
		},
		{
			name: "Validate of a target",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ N string }\n\n" +
					"func (*A) ValidateShallow(stop Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ N string }\n\n" +
					"func (A) Other() int { return 0 }\n",
			},
			want: []string{"method ValidateShallow of", ".A"},
		},
		{
			name: "Validate of an implementor no target holds",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ N string }\n\n" +
					"type H struct{ C C }\n\ntype C struct{ N string }\n\n" +
					"func (C) Validate(x Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ N string }\n\n" +
					"type H struct{ C C }\n\ntype C struct{ N string }\n\n" +
					"func (C) Validate() error { return nil }\n",
			},
			want: []string{"method Validate of", ".C"},
		},
		{
			name: "IsZero of a field type",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ Z Z }\n\n" +
					"type Z int\n\nfunc (Z) IsZero() Missing { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate hook=False\ntype A struct{ Z Z }\n\n" +
					"type Z int\n\nfunc (Z) IsZero() bool { return false }\n",
			},
			want: []string{"method IsZero of", ".Z"},
		},
		{
			name: "pointer type of a package outside the run",
			files: map[string]string{
				"a/a.go": "package a\n\nimport \"github.com/ngicks/kama/kamalib/" +
					"generator/validator/testdata/inline/" +
					"TestTypeErrorsInvalidReads_pointer_type_of_a_package_outside_the_run/b\"\n\n" +
					"//kama:validate hook=False\ntype A struct{ P b.P }\n",
				"b/b.go": "package b\n\ntype P [2]struct{ X []Missing }\n",
			},
			fixed: map[string]string{
				"b/b.go": "package b\n\ntype P [2]struct{ X []int }\n",
			},
			only: "a",
			want: []string{".A holds", "b.P"},
		},
		{
			name: "hook of a field",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate\ntype A struct{ N string }\n\n" +
					"func (A) validateN(stop Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate\ntype A struct{ N string }\n\n" +
					"func (A) validateN(stop bool) error { return nil }\n",
			},
			want: []string{"hook validateN", ".A"},
		},
		{
			name: "pre function of a target",
			files: map[string]string{
				"a/a.go": "package a\n\n//kama:validate pre=\"pre\", hook=False\n" +
					"type A struct{ N string }\n\n" +
					"func pre(v A, stop Missing) error { return nil }\n",
			},
			fixed: map[string]string{
				"a/a.go": "package a\n\n//kama:validate pre=\"pre\", hook=False\n" +
					"type A struct{ N string }\n\n" +
					"func pre(v A, stop bool) error { return nil }\n",
			},
			want: []string{"names pre", ".A"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, load := gentest.Stage(t, tc.files)
			if tc.only != "" {
				load.Patterns = []string{"./" + path.Join(gentest.InlineDir(t), tc.only)}
			}

			_, _, err := tolerantFiles(t, f, load, true)
			assert.ErrorIs(t, err, typequery.ErrInvalidType)

			for _, w := range tc.want {
				assert.ErrorContains(t, err, w)
			}

			dir := gentest.InlineDir(t)
			for name, src := range tc.fixed {
				assert.NilError(t, f.Write(t.Context(), path.Join(dir, name), []byte(src)))
			}

			files, _, err := tolerantFiles(t, f, load, false)
			assert.NilError(t, err)
			assert.Assert(t, strings.Contains(validateFileOf(t, files), ") Validate("))
		})
	}
}

// TestTypeErrorsOtherMethod generates for a target whose method of a name
// the generator does not read refers to a type that is not generated.
func TestTypeErrorsOtherMethod(t *testing.T) {
	f, load := gentest.Stage(t, map[string]string{
		"a/a.go": strings.Replace(ruled, "%s", "N", 1) +
			"\nfunc (A) Use() APartial { return APartial{} }\n",
	})

	files, warnings, err := tolerantFiles(t, f, load, true)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(validateFileOf(t, files), ") Validate("))
	assert.ErrorIs(t, warnings[0], base.ErrTypeErrors)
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
			src := "package a\n\n//kama:validate hook=False\ntype A struct {\n\tN string\n\tX T\n}\n\n"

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
			assert.Assert(t, strings.Contains(validateFileOf(t, files), ") Validate("))
		})
	}
}
