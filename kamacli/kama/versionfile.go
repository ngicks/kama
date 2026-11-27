package kama

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/kama/kamalib/generator/textmod"
	_ "github.com/ngicks/kama/kamalib/proc/gopackages"
	_ "github.com/ngicks/kama/kamalib/proc/overlayfs"
	"github.com/ngicks/kama/kamalib/workflow"
)

// ErrNoVersion is wrapped by the error about a module whose packages tag no
// version with the id.
var ErrNoVersion = errors.New("kama: no version is tagged")

// versionMod sets the value tagged with the id to the version of the vars.
const versionMod = "{{ .Vars.version }}"

// taggedVersion is the version the spec tagged //kama:textmod <id> holds,
// as a textmod run in inspect mode read it.
type taggedVersion struct {
	record  textmod.Record
	current exver.Version
	// warnings are the warnings of textmod, such as an id tagged twice.
	warnings []error
}

// readVersion reads the spec tagged //kama:textmod <id> in the packages of
// the module in moduleDir with textmod in inspect mode. It writes nothing.
func readVersion(ctx context.Context, moduleDir, id string) (taggedVersion, error) {
	records, warnings, err := runTextmod(ctx, moduleDir, map[string]any{"inspect": true}, false)
	if err != nil {
		return taggedVersion{}, err
	}

	r, ok := records.Lookup(id)
	if !ok {
		return taggedVersion{}, fmt.Errorf(
			"%w: no spec in the packages of %s carries //kama:textmod %s",
			ErrNoVersion, moduleDir, id,
		)
	}

	cur, ok := r.Before.Value.(exver.Version)
	if !ok {
		return taggedVersion{}, fmt.Errorf(
			"%s: the value tagged %q is no version; tag it with format=\"ver\"", r.File, id,
		)
	}

	return taggedVersion{record: r, current: cur, warnings: warnings}, nil
}

// sets reports whether writing v changes the spec. textmod writes the
// String of the version and keeps a string equal to the one the source
// holds.
func (tv taggedVersion) sets(v exver.Version) bool {
	s, err := strconv.Unquote(tv.record.Before.Literal)
	return err != nil || s != v.String()
}

// writeVersion sets the spec tagged //kama:textmod <id> in the module in
// moduleDir to v with textmod, and copies the file down through the
// formatter of the overlay.
func writeVersion(ctx context.Context, moduleDir, id string, v exver.Version) error {
	records, _, err := runTextmod(ctx, moduleDir, map[string]any{
		"mods": map[string]any{id: versionMod},
		"vars": map[string]any{"version": v.String()},
	}, true)
	if err != nil {
		return err
	}

	r, ok := records.Lookup(id)
	if after, isVer := r.After.Value.(exver.Version); !ok || !isVer ||
		after.String() != v.String() {
		return fmt.Errorf("textmod did not set the version tagged %q to %s", id, v)
	}

	return nil
}

// runTextmod runs a workflow graph on the module in moduleDir: it loads the
// packages of the module, runs the textmod step replace with param, and
// copies the staged files down when copyDown is set. It returns the
// records of replace, which it reads from the textmod Proc of the graph,
// and the warnings of replace.
//
// The packages are loaded with allow_type_errors: textmod reads the syntax
// trees, and the version of a module that does not compile is still read
// and written. For the same reason the copy down skips its compile check.
func runTextmod(
	ctx context.Context,
	moduleDir string,
	param map[string]any,
	copyDown bool,
) (textmod.Records, []error, error) {
	root, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, nil, err
	}

	const step = "replace"

	steps := map[string]workflow.Step{
		"root": {Proc: "overlayfs.open", Param: map[string]any{"root": root}},
		"load": {
			Proc:  "packages.load",
			In:    workflow.Names{"root"},
			Param: map[string]any{"allow_type_errors": true},
		},
		step: {
			Proc:  textmod.ProcKind(),
			In:    workflow.Names{"load"},
			Out:   workflow.Names{"root"},
			Param: param,
		},
	}

	if copyDown {
		steps["final"] = workflow.Step{
			Proc:  "overlayfs.copy_down",
			In:    workflow.Names{"root"},
			After: workflow.Names{step},
			Param: map[string]any{"fast_ignore_compile_errors": true},
		}
	}

	g, err := workflow.Spec{Version: workflow.SpecVersion, Steps: steps}.
		Build(ctx, workflow.DefaultRegistry)
	if err != nil {
		return nil, nil, err
	}

	var warnings []error

	err = g.Run(ctx, workflow.ProgressControl{
		OnWarning: func(s string, w error) {
			if s == step {
				warnings = append(warnings, w)
			}
		},
	})
	if err != nil {
		return nil, nil, err
	}

	p, _ := g.Proc(step)

	tp, ok := p.(*textmod.Proc)
	if !ok {
		return nil, nil, fmt.Errorf(
			"the proc of %s is %T, not a textmod Proc",
			textmod.ProcKind(),
			p,
		)
	}

	records, _ := tp.Records()

	return records, warnings, nil
}
