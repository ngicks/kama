package enum

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	pkggopackages "github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/proc/gopackages"
	_ "github.com/ngicks/kama/kamalib/proc/overlayfs"
	"github.com/ngicks/kama/kamalib/workflow"
)

const fixtureDir = "internal/fixture"

func TestFixtureSpecBuild(t *testing.T) {
	gentest.BuildSpecs(t, fixtureDir)
}

type procInstance interface {
	Param(p base.ParamOf[ProcParam]) error
	In(pkgs *gopackages.Packages)
	Out(f *overlayfs.Fs)
	Files(ctx context.Context, r workflow.Reporter) ([]base.File, error)
}

// TestFixtureUpToDate runs the proc on the fixture as spec.yaml does. The
// run yields every file it edits, and each equals the file on disk.
func TestFixtureUpToDate(t *testing.T) {
	ctx := t.Context()

	f, err := overlayfs.New(fixtureDir)
	assert.NilError(t, err)

	defer f.Close()

	pkgs, err := pkggopackages.Load(ctx, f, pkggopackages.Options{Patterns: []string{"./..."}})
	assert.NilError(t, err)

	inst, err := NewProc().Instantiate(ctx, false)
	assert.NilError(t, err)

	i, ok := inst.(procInstance)
	assert.Assert(t, ok, "%T", inst)
	assert.NilError(t, i.Param(base.ParamOf[ProcParam]{}))
	i.In(&gopackages.Packages{Pkgs: pkgs})
	i.Out(f)

	r := &gentest.RecordReporter{}
	files, err := i.Files(ctx, r)
	assert.NilError(t, err)
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	var paths []string

	for _, file := range files {
		paths = append(paths, file.Path)

		want, err := os.ReadFile(filepath.Join(fixtureDir, file.Path))
		assert.NilError(t, err)
		assert.Equal(
			t,
			gentest.WithoutGenerated(string(file.Content)),
			gentest.WithoutGenerated(string(want)),
		)
	}

	assert.DeepEqual(t, paths, []string{
		"consts/consts.go",
		"pet/pet.go",
		"pet/zz_gen.helper.kama_enum.go",
		"shape/shape.go",
		"shape/zz_gen.helper.kama_enum.go",
	})
}
