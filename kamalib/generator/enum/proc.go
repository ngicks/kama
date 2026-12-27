package enum

import (
	"context"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
	"github.com/ngicks/kama/kamalib/proc/gopackages"
	"github.com/ngicks/kama/kamalib/workflow"
)

func init() { workflow.Register(GeneratorId().ProcKind(), NewProc) }

// ProcParam configures the proc.
type ProcParam struct {
	// SkipFormat stages the files the proc edits without the formatter of
	// its out. The text the proc inserts then keeps the layout genhelper
	// renders, and the formatter of the project formats it. The shared
	// helper file is formatted still.
	SkipFormat bool `json:"skip_format"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// Default returns the param a spec leaving out every key gives.
func (ProcParam) Default() ProcParam { return ProcParam{} }

// UnknownKeys implements workflow.UnknownKeyer.
func (p *ProcParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// NewProc returns the proc of the generator, the constructor of the kind
// enum.generate in workflow.DefaultRegistry. It runs Generator on the
// packages its in loaded, reading and staging the files in its out. The
// scope of its stale check is the files of the packages.
//
//	Param(base.ParamOf[ProcParam]) error
//	In(*gopackages.Packages)
//	Out(*overlayfs.Fs)
func NewProc() workflow.Proc {
	return base.Proc[base.ParamOf[ProcParam], ProcParam, *gopackages.Packages, Input]{
		Generator: Generator(),
		Input:     procInput,
	}
}

func procInput(
	_ context.Context,
	p ProcParam,
	pkgs *gopackages.Packages,
	out *overlayfs.Fs,
) (Input, base.Scope, error) {
	in := Input{Pkgs: base.SourcePackages(pkgs.Pkgs), Root: out.Root(), SkipFormat: p.SkipFormat}
	return in, in.Scope(), nil
}
