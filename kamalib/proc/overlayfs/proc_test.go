package overlayfs

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs/goformat"
)

func TestStagesThenCopiesDown(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(root, "orig.go"), []byte("package x\n"), 0o644))
	assert.NilError(t, os.WriteFile(
		filepath.Join(root, "go.mod"), []byte("module example.invalid/x\n\ngo 1.27\n"), 0o644,
	))

	openProc := &OpenProc{}
	inst, err := openProc.Instantiate(ctx, false)
	assert.NilError(t, err)

	open := inst.(*openInstance)
	assert.NilError(t, open.Param(OpenParam{Root: root}))
	assert.NilError(t, open.Run(ctx, gentest.NopReporter{}))

	f := open.AsInput()

	assert.NilError(t, f.Write(ctx, "orig.gen.go", []byte("package x // gen\n")))
	assert.NilError(t, f.Write(ctx, "sub/new.go", []byte("package sub\n")))

	// The merged view shows originals and staged files together.
	got, err := fs.ReadFile(f.FS(), "orig.gen.go")
	assert.NilError(t, err)
	assert.Equal(t, string(got), "package x // gen\n")

	got, err = fs.ReadFile(f.FS(), "orig.go")
	assert.NilError(t, err)
	assert.Equal(t, string(got), "package x\n")

	// The overlay map holds only staged files, keyed by absolute path.
	ov, err := f.Overlay()
	assert.NilError(t, err)
	assert.DeepEqual(t, ov, map[string][]byte{
		filepath.Join(root, "orig.gen.go"):   []byte("package x // gen\n"),
		filepath.Join(root, "sub", "new.go"): []byte("package sub\n"),
	})

	// Nothing reached disk yet.
	_, err = os.Stat(filepath.Join(root, "orig.gen.go"))
	assert.ErrorIs(t, err, fs.ErrNotExist)

	down, err := CopyDownProc{}.Instantiate(ctx, false)
	assert.NilError(t, err)
	assert.NilError(t, down.(*copyDownInstance).Param(CopyDownParam{}))
	down.(*copyDownInstance).In(f)
	assert.NilError(t, down.Run(ctx, gentest.NopReporter{}))

	onDisk, err := os.ReadFile(filepath.Join(root, "sub", "new.go"))
	assert.NilError(t, err)
	assert.Equal(t, string(onDisk), "package sub\n")

	assert.NilError(t, openProc.CleanUp(ctx))
	assert.ErrorIs(t, f.Write(ctx, "late.go", nil), overlayfs.ErrClosed)
}

func TestOpenDryRunTouchesNothing(t *testing.T) {
	ctx := context.Background()
	param := OpenParam{Root: filepath.Join(t.TempDir(), "missing")}

	// A dry-run instance does not look at the root, so a missing one is not
	// reported.
	dry, err := (&OpenProc{}).Instantiate(ctx, true)
	assert.NilError(t, err)
	assert.NilError(t, dry.(*openInstance).Param(param))

	real, err := (&OpenProc{}).Instantiate(ctx, false)
	assert.NilError(t, err)
	assert.ErrorIs(t, real.(*openInstance).Param(param), fs.ErrNotExist)
}

func TestOpenSharesFs(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := &OpenProc{}

	open := func(root string) (*overlayfs.Fs, error) {
		t.Helper()

		inst, err := p.Instantiate(ctx, false)
		assert.NilError(t, err)

		i := inst.(*openInstance)
		assert.NilError(t, i.Param(OpenParam{Root: root}))

		if err := i.Run(ctx, gentest.NopReporter{}); err != nil {
			return nil, err
		}

		return i.AsInput(), nil
	}

	f1, err := open(root)
	assert.NilError(t, err)
	f2, err := open(root)
	assert.NilError(t, err)

	// A file staged through one step is seen by the other.
	assert.NilError(t, f1.Write(ctx, "gen.go", []byte("package x\n")))

	got, err := fs.ReadFile(f2.FS(), "gen.go")
	assert.NilError(t, err)
	assert.Equal(t, string(got), "package x\n")
	assert.Assert(t, f1 == f2)

	_, err = open(t.TempDir())
	assert.ErrorContains(t, err, "is open")

	assert.NilError(t, p.CleanUp(ctx))
	assert.ErrorIs(t, f1.Write(ctx, "late.go", nil), overlayfs.ErrClosed)
}

func TestOpenFs(t *testing.T) {
	ctx := context.Background()
	p := &OpenProc{}

	_, ok := p.Fs()
	assert.Assert(t, !ok)

	inst, err := p.Instantiate(ctx, false)
	assert.NilError(t, err)

	i := inst.(*openInstance)
	assert.NilError(t, i.Param(OpenParam{Root: t.TempDir()}))
	assert.NilError(t, i.Run(ctx, gentest.NopReporter{}))

	f, ok := p.Fs()
	assert.Assert(t, ok)
	assert.Assert(t, f == i.AsInput())

	assert.NilError(t, p.CleanUp(ctx))

	_, ok = p.Fs()
	assert.Assert(t, !ok)
}

func TestOpenFormatter(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := &OpenProc{}

	open := func(formatter []string) (*overlayfs.Fs, error) {
		t.Helper()

		inst, err := p.Instantiate(ctx, false)
		assert.NilError(t, err)

		i := inst.(*openInstance)
		assert.NilError(t, i.Param(OpenParam{Root: root, Formatter: formatter}))

		if err := i.Run(ctx, gentest.NopReporter{}); err != nil {
			return nil, err
		}

		return i.AsInput(), nil
	}

	// The command runs in root and its stdout replaces the content.
	formatter := []string{"sh", "-c", `echo "// $(basename "$PWD")"; cat`}
	f, err := open(formatter)
	assert.NilError(t, err)

	assert.NilError(t, f.Write(ctx, "x.go", []byte("package x\n")))
	got, err := fs.ReadFile(f.FS(), "x.go")
	assert.NilError(t, err)
	assert.Equal(t, string(got), "// "+filepath.Base(root)+"\npackage x\n")

	_, err = open(formatter)
	assert.NilError(t, err)

	_, err = open(nil)
	assert.ErrorContains(t, err, "formatter")

	assert.NilError(t, p.CleanUp(ctx))
}

func TestOpenFormatterParam(t *testing.T) {
	ctx := context.Background()
	missing := OpenParam{Root: t.TempDir(), Formatter: []string{"kama-no-such-formatter"}}

	dry, err := (&OpenProc{}).Instantiate(ctx, true)
	assert.NilError(t, err)
	assert.NilError(t, dry.(*openInstance).Param(missing))
	assert.ErrorIs(
		t,
		dry.(*openInstance).Param(OpenParam{Formatter: []string{""}}),
		goformat.ErrEmptyArgv,
	)

	real, err := (&OpenProc{}).Instantiate(ctx, false)
	assert.NilError(t, err)
	assert.ErrorIs(t, real.(*openInstance).Param(missing), exec.ErrNotFound)
}

func TestCopyDownSkipsCheckWithoutGoFiles(t *testing.T) {
	ctx := context.Background()
	// The root is not a Go module, so a package load in it fails.
	root := t.TempDir()

	f, err := overlayfs.New(root)
	assert.NilError(t, err)

	defer f.Close()

	assert.NilError(t, f.Write(ctx, "notes.txt", []byte("notes\n")))

	down, err := CopyDownProc{}.Instantiate(ctx, false)
	assert.NilError(t, err)
	assert.NilError(t, down.(*copyDownInstance).Param(CopyDownParam{}))
	down.(*copyDownInstance).In(f)
	assert.NilError(t, down.Run(ctx, gentest.NopReporter{}))

	onDisk, err := os.ReadFile(filepath.Join(root, "notes.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(onDisk), "notes\n")
}

func TestCopyDownReportsUnformatted(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	f, err := overlayfs.New(root)
	assert.NilError(t, err)

	defer f.Close()

	assert.NilError(t, f.WriteUnformatted("a.txt", []byte("a\n")))
	assert.NilError(t, f.WriteUnformatted("b.txt", []byte("b\n")))
	assert.NilError(t, f.WriteFormatted("c.txt", []byte("c\n")))

	down, err := CopyDownProc{}.Instantiate(ctx, false)
	assert.NilError(t, err)
	assert.NilError(t, down.(*copyDownInstance).Param(CopyDownParam{}))
	down.(*copyDownInstance).In(f)

	r := &gentest.RecordReporter{}
	assert.NilError(t, down.Run(ctx, r))
	assert.DeepEqual(t, r.Messages, []string{"2 files staged without the formatter"})

	// The staged content reaches the disk as it is.
	onDisk, err := os.ReadFile(filepath.Join(root, "a.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(onDisk), "a\n")
}

func TestCopyDownParamRejectsEmptyPattern(t *testing.T) {
	down, err := CopyDownProc{}.Instantiate(context.Background(), true)
	assert.NilError(t, err)
	assert.ErrorContains(
		t, down.(*copyDownInstance).Param(CopyDownParam{Patterns: []string{""}}), "empty pattern",
	)
}

// TestCopyDownAllowTypeErrors stages a file next to a hand-written file
// that does not compile. With allow_type_errors, the staged file reaches
// the disk and the error of the other file is warned about. A staged file
// that does not compile stops the copy down.
func TestCopyDownAllowTypeErrors(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	for name, src := range map[string]string{
		"go.mod":    "module example.com/m\n\ngo 1.22\n",
		"p/hand.go": "package p\n\nvar _ = Gone\n",
	} {
		assert.NilError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755))
		assert.NilError(t, os.WriteFile(filepath.Join(root, name), []byte(src), 0o644))
	}

	run := func(staged string, allow bool) (*gentest.RecordReporter, error) {
		f, err := overlayfs.New(root)
		assert.NilError(t, err)

		defer f.Close()

		assert.NilError(t, f.Write(ctx, "p/gen.go", []byte(staged)))

		down, err := CopyDownProc{}.Instantiate(ctx, false)
		assert.NilError(t, err)

		i := down.(*copyDownInstance)
		assert.NilError(t, i.Param(CopyDownParam{}))
		assert.NilError(t, i.Settings(map[string]any{"allow_type_errors": allow}))
		i.In(f)

		r := &gentest.RecordReporter{}

		return r, i.Run(ctx, r)
	}

	_, err := run("package p\n\nvar Gen = 1\n", false)
	assert.ErrorContains(t, err, "staged files do not compile")

	_, err = run("package p\n\nvar Gen = Missing\n", true)
	assert.ErrorContains(t, err, "gen.go")

	_, statErr := os.Stat(filepath.Join(root, "p/gen.go"))
	assert.ErrorIs(t, statErr, fs.ErrNotExist)

	r, err := run("package p\n\nvar Gen = 1\n", true)
	assert.NilError(t, err)
	assert.Equal(t, len(r.Warnings), 1, "%v", r.Warnings)
	assert.ErrorIs(t, r.Warnings[0], ErrUnstagedErrors)

	onDisk, err := os.ReadFile(filepath.Join(root, "p/gen.go"))
	assert.NilError(t, err)
	assert.Equal(t, string(onDisk), "package p\n\nvar Gen = 1\n")
}

func TestFailsTolerant(t *testing.T) {
	staged := map[string][]byte{"/r/p/gen.go": nil}

	for pos, want := range map[string]bool{
		"":                    true,
		"-":                   true,
		"/r/p/gen.go:3:5":     true,
		"/r/p/gen.go":         true,
		"/r/p/hand.go:1:9":    false,
		"/r/p/gen.go.bak:1:1": false,
	} {
		assert.Equal(t, failsTolerant(pos, staged), want, "%q", pos)
	}
}
