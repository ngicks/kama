package jsonschema

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	procpackages "github.com/ngicks/kama/kamalib/proc/gopackages"
)

// settingInstance is an instance of the proc taking the settings of a step.
type settingInstance interface {
	procInstance
	Settings(s map[string]any) error
}

// TestProcIgnoresAllowTypeErrors runs the proc with the setting
// allow_type_errors false over a package holding an error that no
// generated name explains. The load warns, and the proc generates.
func TestProcIgnoresAllowTypeErrors(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go":               "package api\n\nvar _ = gone()\n",
		"api/kama_jsonschema.json": procSchema,
	})

	r := &gentest.RecordReporter{}

	pkgs, err := loadStep(
		t,
		f,
		procpackages.ProcParam{Patterns: []string{"./" + inline(t, "api")}},
		true,
		r,
	)
	assert.NilError(t, err)
	assert.Equal(t, len(r.Warnings), 1, "%v", r.Warnings)
	assert.ErrorIs(t, r.Warnings[0], procpackages.ErrPackageErrors)
	assert.ErrorContains(t, r.Warnings[0], "undefined: gone")

	i, ok := newInstance(t, gentest.Now()).(settingInstance)
	assert.Assert(t, ok)
	assert.NilError(t, i.Param(ProcParamPartial{}))
	assert.NilError(t, i.Settings(map[string]any{"allow_type_errors": false}))
	i.In(pkgs)
	i.Out(f)
	assert.NilError(t, i.Run(context.Background(), r))

	got, err := fs.ReadFile(f.FS(), inline(t, "api/api.kama_jsonschema.go"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(got), "type Pet struct"), string(got))
}
