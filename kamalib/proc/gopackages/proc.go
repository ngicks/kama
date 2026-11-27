// Package gopackages provides the proc that loads Go packages from an
// overlayfs.Fs.
package gopackages

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
	"github.com/ngicks/kama/kamalib/workflow"
)

func init() { workflow.Register("packages.load", NewProc) }

// ErrPackageErrors is wrapped by the warning about the errors of a package
// a load with the setting allow_type_errors keeps.
var ErrPackageErrors = errors.New("gopackages: package kept with errors")

// Packages is the result of a load.
type Packages struct {
	Pkgs []*packages.Package
}

// ProcParam configures Proc.
type ProcParam struct {
	// Patterns are package patterns. Empty means "./...".
	Patterns []string `json:"patterns"`
	// BuildFlags are passed to the build system, for example "-tags=foo".
	BuildFlags []string `json:"build_flags"`
	// Tests also loads test packages.
	Tests bool `json:"tests"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys implements workflow.UnknownKeyer.
func (p *ProcParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// Proc loads packages from the project as its in shows it, generated files
// included. It takes the setting allow_type_errors, as
// workflow.SettingTaker describes: a step param key or a key of the
// defaults of the spec. With it set, the proc keeps the packages that do
// not type-check, as gopackages.Options.AllowTypeErrors tells, and warns,
// wrapping ErrPackageErrors, about the errors of each package it keeps, in
// package path order. A generated file that does not compile yet or no
// longer compiles then does not stop the generators reading the packages. It keeps the packages of
// the last run, which Packages returns.
//
//	Param(ProcParam) error
//	In(*overlayfs.Fs)
//	Out()
//	AsInput() *Packages
type Proc struct {
	loaded *Packages
}

// NewProc returns a new Proc.
func NewProc() workflow.Proc { return &Proc{} }

// Packages returns the packages the last run loaded, and false when no run
// has loaded any. The AsInput value of the step is the same Packages.
func (p *Proc) Packages() (*Packages, bool) { return p.loaded, p.loaded != nil }

func (*Proc) ParamType() reflect.Type { return reflect.TypeFor[ProcParam]() }

func (*Proc) InTypes() []reflect.Type {
	return []reflect.Type{reflect.TypeFor[*overlayfs.Fs]()}
}

func (*Proc) OutTypes() []reflect.Type { return nil }

func (*Proc) AsInputType() reflect.Type { return reflect.TypeFor[*Packages]() }

func (p *Proc) Instantiate(context.Context, bool) (workflow.Instance, error) {
	return &instance{proc: p}, nil
}

func (*Proc) CleanUp(context.Context) error { return nil }

// SettingKeys implements workflow.SettingTaker.
func (*Proc) SettingKeys() []string { return []string{gopackages.AllowTypeErrorsKey} }

type instance struct {
	proc  *Proc
	param ProcParam
	// allowTypeErrors is the setting allow_type_errors of the step.
	allowTypeErrors bool
	fs              *overlayfs.Fs
}

func (i *instance) Param(p ProcParam) error {
	if slices.Contains(p.Patterns, "") {
		return errors.New("gopackages: empty pattern")
	}

	if len(p.Patterns) == 0 {
		p.Patterns = []string{"./..."}
	}

	i.param = p

	return nil
}

func (i *instance) Settings(s map[string]any) error {
	allow, err := workflow.BoolSetting(s, gopackages.AllowTypeErrorsKey)
	i.allowTypeErrors = allow

	return err
}

func (i *instance) In(fs *overlayfs.Fs) { i.fs = fs }

func (i *instance) Out() {}

func (i *instance) AsInput() *Packages { return i.proc.loaded }

func (i *instance) Run(ctx context.Context, rep workflow.Reporter) error {
	i.proc.loaded = nil

	pkgs, err := gopackages.Load(ctx, i.fs, gopackages.Options{
		Patterns:        i.param.Patterns,
		BuildFlags:      i.param.BuildFlags,
		Tests:           i.param.Tests,
		AllowTypeErrors: i.allowTypeErrors,
	})
	if err != nil {
		return err
	}

	for path, errs := range opiter.MapsSorted(gopackages.Errors(pkgs)) {
		rep.Warn(fmt.Errorf("%w: %w", ErrPackageErrors, gopackages.PackageErrors{path: errs}))
	}

	i.proc.loaded = &Packages{Pkgs: pkgs}

	return nil
}
