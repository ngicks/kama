package textmod

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
	"github.com/ngicks/kama/kamalib/proc/gopackages"
	"github.com/ngicks/kama/kamalib/workflow"
)

// ProcKind returns the kind of the proc in workflow.DefaultRegistry,
// textmod.replace. The proc replaces text in files, so its verb is not
// generate.
func ProcKind() string { return GeneratorId().ProcKindVerb("replace") }

func init() { workflow.Register(ProcKind(), NewProc) }

// ProcParam configures the proc.
type ProcParam struct {
	// Mods maps an id to the source of the text/template computing the new
	// value of the spec tagged with it.
	Mods map[string]string `json:"mods"`
	// Vars are the caller values a template reads as .Vars.
	Vars map[string]any `json:"vars"`
	// Inspect runs the step in inspect mode: it runs the mods and stages no
	// file.
	Inspect bool `json:"inspect"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// Default returns the values a ProcParam takes for the keys a spec leaves
// out: no mods and no vars.
func (ProcParam) Default() ProcParam { return ProcParam{} }

// UnknownKeys implements workflow.UnknownKeyer.
func (p *ProcParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// Proc runs the generator on the packages its in loaded, reading and
// staging the files in its out. It has no stale check: the generator puts
// no generated mark on a file. It takes optional inputs of any type, which
// the templates read through the function input. It keeps the records of
// the last run, which Records returns, and the AsInput value of the step is
// the same records.
//
//	Param(base.ParamOf[ProcParam]) error
//	In(*gopackages.Packages)
//	Out(*overlayfs.Fs)
//	Optional(map[string]any)
//	AsInput() Records
type Proc struct {
	records Records
	ran     bool
}

// NewProc returns a new Proc. It is the constructor of the kind
// textmod.replace in workflow.DefaultRegistry.
func NewProc() workflow.Proc { return &Proc{} }

// Records returns the records of the last run, and false when no run has
// succeeded or the last one failed.
func (p *Proc) Records() (Records, bool) { return slices.Clone(p.records), p.ran }

func (p *Proc) ParamType() reflect.Type       { return baseProc(nil).ParamType() }
func (p *Proc) InTypes() []reflect.Type       { return baseProc(nil).InTypes() }
func (p *Proc) OutTypes() []reflect.Type      { return baseProc(nil).OutTypes() }
func (p *Proc) OptionalType() reflect.Type    { return baseProc(nil).OptionalType() }
func (p *Proc) AsInputType() reflect.Type     { return reflect.TypeFor[Records]() }
func (p *Proc) CleanUp(context.Context) error { return nil }

// SettingKeys implements workflow.SettingTaker as base.Proc does.
func (p *Proc) SettingKeys() []string { return baseProc(nil).SettingKeys() }

// Instantiate returns an instance running the generator with a [Replace]
// of its own, which keeps the records of the run until the instance hands
// them to p.
func (p *Proc) Instantiate(ctx context.Context, dryRun bool) (workflow.Instance, error) {
	rp := &Replace{}

	inst, err := baseProc(rp).Instantiate(ctx, dryRun)
	if err != nil {
		return nil, err
	}

	bi, ok := inst.(baseInstance)
	if !ok {
		return nil, fmt.Errorf("textmod: the instance of base.Proc is %T", inst)
	}

	return &instance{baseInstance: bi, proc: p, replace: rp}, nil
}

// baseProc returns the base.Proc running the generator of rp, which keeps
// the records of the run. A nil rp gives a proc to read the types from.
func baseProc(
	rp *Replace,
) base.Proc[base.ParamOf[ProcParam], ProcParam, *gopackages.Packages, Input] {
	gen := Generator()
	if rp != nil {
		gen = rp.Generator()
	}

	return base.Proc[base.ParamOf[ProcParam], ProcParam, *gopackages.Packages, Input]{
		Generator:     gen,
		Check:         checkParam,
		Input:         procInput,
		TakesOptional: true,
	}
}

// baseInstance is the instance of the base.Proc of a step.
type baseInstance interface {
	Param(p base.ParamOf[ProcParam]) error
	In(pkgs *gopackages.Packages)
	Out(f *overlayfs.Fs)
	Optional(in map[string]any)
	Settings(s map[string]any) error
	Run(ctx context.Context, r workflow.Reporter) error
	Files(ctx context.Context, r workflow.Reporter) ([]base.File, error)
}

type instance struct {
	baseInstance

	proc    *Proc
	replace *Replace
}

func (i *instance) Run(ctx context.Context, r workflow.Reporter) error {
	i.proc.records, i.proc.ran = nil, false

	if err := i.baseInstance.Run(ctx, r); err != nil {
		return err
	}

	i.proc.records, i.proc.ran = i.replace.Records(), true

	return nil
}

func (i *instance) AsInput() Records { return slices.Clone(i.proc.records) }

// checkParam parses every mod with functions bound to an empty Run, so a
// dry run reports a template that does not parse. Parsing calls no
// function, so input passes before the optional inputs exist.
func checkParam(p ProcParam) error {
	funcs, err := Funcs(Run{})
	if err != nil {
		return err
	}

	var errs []error

	for _, id := range slices.Sorted(maps.Keys(p.Mods)) {
		if _, err := ParseMod(id, p.Mods[id], funcs); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func procInput(
	_ context.Context,
	p ProcParam,
	pkgs *gopackages.Packages,
	out *overlayfs.Fs,
) (Input, base.Scope, error) {
	return Input{
		Pkgs:    base.SourcePackages(pkgs.Pkgs),
		Root:    out.Root(),
		Mods:    p.Mods,
		Vars:    p.Vars,
		Inspect: p.Inspect,
	}, base.Scope{}, nil
}
