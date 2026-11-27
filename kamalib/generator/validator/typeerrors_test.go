package validator

import (
	"context"
	"path"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/utils/base"
	"github.com/ngicks/kama/kamalib/generator/utils/gentest"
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
