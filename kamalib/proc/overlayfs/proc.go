// Package overlayfs provides the procs that open and copy down an
// overlayfs.Fs.
package overlayfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs/goformat"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
	"github.com/ngicks/kama/kamalib/workflow"
)

func init() {
	workflow.Register("overlayfs.open", NewOpenProc)
	workflow.Register("overlayfs.copy_down", NewCopyDownProc)
}

var fsType = reflect.TypeFor[*overlayfs.Fs]()

// ErrUnstagedErrors is wrapped by the warning about the errors of files
// copy down does not stage, which the setting allow_type_errors tolerates.
var ErrUnstagedErrors = errors.New("overlayfs: copy down: errors outside the staged files")

// OpenParam configures OpenProc.
type OpenParam struct {
	// Root is the project directory. Empty means the working directory.
	Root string `json:"root"`
	// Formatter is the argv of the command that formats Go files on write.
	// It reads the source on stdin and writes the result to stdout, and it
	// runs in Root. Empty means goformat.Imports, in process.
	Formatter []string `json:"formatter"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys implements workflow.UnknownKeyer.
func (p *OpenParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// OpenProc opens the project directory and offers it to other steps.
//
// Every overlayfs.open step has an OpenProc of its own, and the OpenProc
// holds the filesystem of the step. The run of the step opens it, and every
// step naming the step gets the same filesystem, so files staged through
// any of them reach the final copy down. An OpenProc that is open already
// fails a run naming another root or formatter. CleanUp closes the
// filesystem at the end of the run.
//
// Every step must have an OpenProc of its own, so register NewOpenProc
// rather than a shared value.
//
//	Param(OpenParam) error
//	In()
//	Out()
//	AsInput() *overlayfs.Fs
type OpenProc struct {
	mu        sync.Mutex
	root      string
	formatter []string
	fs        *overlayfs.Fs
}

// NewOpenProc returns a new OpenProc.
func NewOpenProc() workflow.Proc { return &OpenProc{} }

func (*OpenProc) ParamType() reflect.Type   { return reflect.TypeFor[OpenParam]() }
func (*OpenProc) InTypes() []reflect.Type   { return nil }
func (*OpenProc) OutTypes() []reflect.Type  { return nil }
func (*OpenProc) AsInputType() reflect.Type { return fsType }

// Fs returns the filesystem a run of the step opened, and false when no
// run has opened one. CleanUp closes the filesystem, after which Fs
// returns false.
func (p *OpenProc) Fs() (*overlayfs.Fs, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.fs, p.fs != nil
}

func (p *OpenProc) Instantiate(_ context.Context, dryRun bool) (workflow.Instance, error) {
	return &openInstance{proc: p, dryRun: dryRun}, nil
}

func (p *OpenProc) CleanUp(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.fs == nil {
		return nil
	}

	err := p.fs.Close()
	p.root, p.formatter, p.fs = "", nil, nil

	return err
}

// open returns the filesystem for root, opening it on first use.
func (p *OpenProc) open(root string, formatter []string) (*overlayfs.Fs, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.fs != nil {
		if root != p.root {
			return nil, fmt.Errorf("overlayfs: %q is open, cannot open %q", p.root, root)
		}

		if !slices.Equal(formatter, p.formatter) {
			return nil, fmt.Errorf(
				"overlayfs: %q is open with formatter %q, cannot use %q",
				p.root, p.formatter, formatter,
			)
		}

		return p.fs, nil
	}

	var opts []overlayfs.Option
	if len(formatter) > 0 {
		opts = append(opts, overlayfs.WithFormatter(goformat.Command{Argv: formatter, Dir: root}))
	}

	f, err := overlayfs.New(root, opts...)
	if err != nil {
		return nil, err
	}

	p.root, p.formatter, p.fs = root, formatter, f

	return f, nil
}

type openInstance struct {
	proc      *OpenProc
	dryRun    bool
	root      string
	formatter []string
	fs        *overlayfs.Fs
}

func (i *openInstance) Param(p OpenParam) error {
	root := p.Root
	if root == "" {
		root = "."
	}

	if len(p.Formatter) > 0 && p.Formatter[0] == "" {
		return fmt.Errorf("overlayfs: formatter: %w", goformat.ErrEmptyArgv)
	}

	if !i.dryRun {
		// A path with a separator is resolved against Root when the command
		// runs, so only a bare name can be looked up here.
		if len(p.Formatter) > 0 && !strings.ContainsRune(p.Formatter[0], filepath.Separator) {
			if _, err := exec.LookPath(p.Formatter[0]); err != nil {
				return fmt.Errorf("overlayfs: formatter: %w", err)
			}
		}

		abs, err := filepath.Abs(root)
		if err != nil {
			return err
		}

		info, err := os.Stat(abs)
		if err != nil {
			return err
		}

		if !info.IsDir() {
			return fmt.Errorf("overlayfs: %q is not a directory", abs)
		}

		root = abs
	}

	i.root, i.formatter = root, p.Formatter

	return nil
}

func (i *openInstance) In() {}

func (i *openInstance) Out() {}

func (i *openInstance) Run(context.Context, workflow.Reporter) error {
	f, err := i.proc.open(i.root, i.formatter)
	if err != nil {
		return err
	}

	i.fs = f

	return nil
}

func (i *openInstance) AsInput() *overlayfs.Fs { return i.fs }

// CopyDownParam configures CopyDownProc.
type CopyDownParam struct {
	// FastIgnoreCompileErrors skips the check that the staged Go files
	// compile. The step gets faster, and staged code that does not compile
	// reaches the project directory.
	FastIgnoreCompileErrors bool `json:"fast_ignore_compile_errors"`
	// Patterns are the package patterns the check loads. Empty means
	// "./...".
	Patterns []string `json:"patterns"`
	// BuildFlags are passed to the build system by the check, for example
	// "-tags=foo".
	BuildFlags []string `json:"build_flags"`
	// Tests makes the check load test packages too.
	Tests bool `json:"tests"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys implements workflow.UnknownKeyer.
func (p *CopyDownParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// CopyDownProc copies every staged file of its in into the project
// directory.
//
// It first checks that the staged Go files compile: it loads the packages
// of the project with the staged files on top, as gopackages.Load does, and
// fails without copying anything when a loaded package has an error. The
// formatter of the filesystem rejects only source that does not parse, so
// this check is what keeps code with type errors off the disk. The check is
// skipped when no Go file is staged, and when
// CopyDownParam.FastIgnoreCompileErrors is set.
//
// It copies the files as they are staged and runs no formatter. After the
// copy it reports through the reporter how many of them were staged without
// the formatter, as overlayfs.Fs.UnformattedFiles lists them, when any was.
//
// It takes the setting allow_type_errors, as workflow.SettingTaker
// describes. With it set, the check fails only on the errors of the staged
// files and on errors that name no file, and it warns about the errors of
// the other files, wrapping ErrUnstagedErrors. A run regenerating the code
// of a package whose hand-written code does not compile then copies the
// regenerated files down, while generated code that does not compile still
// stops it.
//
// The check tells the errors apart by the file they lie in, not by their
// cause. With the setting, an error in a hand-written file passes with a
// warning even when the staged files caused it: a regenerated file that
// drops or renames a name a hand-written caller uses copies down, and the
// caller stops compiling. Read the warnings of a tolerant run.
//
//	Param(CopyDownParam) error
//	In(*overlayfs.Fs)
//	Out()
type CopyDownProc struct{}

// NewCopyDownProc returns a new CopyDownProc.
func NewCopyDownProc() workflow.Proc { return CopyDownProc{} }

func (CopyDownProc) ParamType() reflect.Type   { return reflect.TypeFor[CopyDownParam]() }
func (CopyDownProc) InTypes() []reflect.Type   { return []reflect.Type{fsType} }
func (CopyDownProc) OutTypes() []reflect.Type  { return nil }
func (CopyDownProc) AsInputType() reflect.Type { return nil }

func (CopyDownProc) Instantiate(context.Context, bool) (workflow.Instance, error) {
	return &copyDownInstance{}, nil
}

func (CopyDownProc) CleanUp(context.Context) error { return nil }

// SettingKeys implements workflow.SettingTaker.
func (CopyDownProc) SettingKeys() []string { return []string{gopackages.AllowTypeErrorsKey} }

type copyDownInstance struct {
	param CopyDownParam
	// allowTypeErrors is the setting allow_type_errors of the step.
	allowTypeErrors bool
	in              *overlayfs.Fs
}

func (i *copyDownInstance) Settings(s map[string]any) error {
	allow, err := workflow.BoolSetting(s, gopackages.AllowTypeErrorsKey)
	i.allowTypeErrors = allow

	return err
}

func (i *copyDownInstance) Param(p CopyDownParam) error {
	if slices.Contains(p.Patterns, "") {
		return errors.New("overlayfs: copy down: empty pattern")
	}

	if len(p.Patterns) == 0 {
		p.Patterns = []string{"./..."}
	}

	i.param = p

	return nil
}

func (i *copyDownInstance) In(in *overlayfs.Fs) { i.in = in }

func (i *copyDownInstance) Out() {}

func (i *copyDownInstance) Run(ctx context.Context, rep workflow.Reporter) error {
	if !i.param.FastIgnoreCompileErrors {
		if err := i.checkCompiles(ctx, rep); err != nil {
			return err
		}
	}

	if err := i.in.CopyDown(ctx); err != nil {
		return err
	}

	if n := len(i.in.UnformattedFiles()); n > 0 {
		rep.Progress(fmt.Sprintf("%s staged without the formatter", stagedCount(n)))
	}

	return nil
}

func stagedCount(n int) string {
	if n == 1 {
		return "1 file"
	}

	return fmt.Sprintf("%d files", n)
}

// checkCompiles fails when a package of the project, staged files included,
// has an error.
func (i *copyDownInstance) checkCompiles(ctx context.Context, rep workflow.Reporter) error {
	staged, err := i.in.Overlay()
	if err != nil {
		return err
	}

	// A graph staging no Go file may run on a directory that is not a Go
	// module, where a load fails.
	stagesGo := opiter.MapsKeys(staged).
		Any(func(name string) bool { return strings.HasSuffix(name, ".go") })

	if !stagesGo {
		return nil
	}

	pkgs, err := gopackages.Load(ctx, i.in, gopackages.Options{
		Patterns:        i.param.Patterns,
		BuildFlags:      i.param.BuildFlags,
		Tests:           i.param.Tests,
		AllowTypeErrors: i.allowTypeErrors,
	})
	if err != nil {
		return fmt.Errorf("overlayfs: copy down: staged files do not compile: %w", err)
	}

	if !i.allowTypeErrors {
		return nil
	}

	inStaged, outside := gopackages.PackageErrors{}, gopackages.PackageErrors{}

	for path, errs := range gopackages.Errors(pkgs) {
		for _, e := range errs {
			if failsTolerant(e.Pos, staged) {
				inStaged[path] = append(inStaged[path], e)
			} else {
				outside[path] = append(outside[path], e)
			}
		}
	}

	for path, errs := range opiter.MapsSorted(outside) {
		rep.Warn(fmt.Errorf("%w: %w", ErrUnstagedErrors, gopackages.PackageErrors{path: errs}))
	}

	if len(inStaged) > 0 {
		return fmt.Errorf("overlayfs: copy down: staged files do not compile: %w", inStaged)
	}

	return nil
}

// failsTolerant reports whether an error at pos, as go/packages spells it,
// fails the check under allow_type_errors: it names no file, or it lies in
// a file of staged. go/packages spells an error at no position as "-", or
// leaves the position empty.
func failsTolerant(pos string, staged map[string][]byte) bool {
	return pos == "" || pos == "-" || inStagedFile(pos, staged)
}

// inStagedFile reports whether pos, the position of an error as go/packages
// spells it, as in /abs/a.go:3:5, lies in a file of staged.
func inStagedFile(pos string, staged map[string][]byte) bool {
	return opiter.MapsKeys(staged).
		Any(func(name string) bool { return pos == name || strings.HasPrefix(pos, name+":") })
}
