package kama

import (
	"context"
	"errors"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/kama/kamalib/generator/textmod"
	"github.com/ngicks/kama/kamalib/generator/utils/base"
)

// ErrNoVersion is wrapped by the error about a module whose packages tag no
// version with the id.
var ErrNoVersion = errors.New("kama: no version is tagged")

// versionEdit is the rewrite of the tagged version that textmod computes.
// It is written by apply only after every check of the release has passed.
type versionEdit struct {
	// moduleDir is the directory of the module, and file the path of the
	// file holding the version, slash-separated and relative to it.
	moduleDir string
	file      string
	current   exver.Version
	next      exver.Version
	// content is the formatted file holding next.
	content  []byte
	warnings []error
}

// versionMod is the template of the mod. It hands the current value and its
// file to the function change of the vars. The function computes the new
// version in Go. One textmod run then reads and writes the one spec its rules
// pick.
const versionMod = `{{ call .Vars.change .Value .File }}`

// planVersionEdit loads the packages of the module in moduleDir and runs
// textmod on the spec tagged //kama:textmod <id>, with change computing
// the new version from the current one. It writes nothing.
//
// The packages are loaded without types: textmod then takes the kind of the
// value from its literal, and the format ver needs a string anyway.
func planVersionEdit(
	ctx context.Context,
	moduleDir, id string,
	change func(exver.Version) (exver.Version, error),
) (versionEdit, error) {
	root, err := filepath.Abs(moduleDir)
	if err != nil {
		return versionEdit{}, err
	}

	pkgs, err := packages.Load(&packages.Config{
		Context: ctx,
		Dir:     root,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
			packages.NeedSyntax,
	}, "./...")
	if err != nil {
		return versionEdit{}, fmt.Errorf("load packages of %s: %w", moduleDir, err)
	}

	if err := packageErrors(pkgs); err != nil {
		return versionEdit{}, err
	}

	ed := versionEdit{moduleDir: moduleDir}

	var (
		found     bool
		changeErr error
	)

	call := func(v any, file string) (string, error) {
		cur, ok := v.(exver.Version)
		if !ok {
			changeErr = fmt.Errorf(
				"%s: the value tagged %q is no version; tag it with format=\"ver\"", file, id,
			)

			return "", changeErr
		}

		next, err := change(cur)
		if err != nil {
			changeErr = err
			return "", err
		}

		found = true
		ed.file, ed.current, ed.next = file, cur, next

		return next.String(), nil
	}

	var rep reporter

	env := base.Env{Reporter: &rep, Out: os.DirFS(root)}
	in := textmod.Input{
		Pkgs: base.SourcePackages(pkgs),
		Root: root,
		Mods: map[string]string{id: versionMod},
		Vars: map[string]any{"change": call},
	}

	var (
		content []byte
		errs    []error
	)

	for out, err := range textmod.Generate(ctx, env, in) {
		if err != nil {
			errs = append(errs, err)
			continue
		}

		if w, ok := out.(base.Whole); ok {
			content = w.Content
		}
	}

	switch {
	case changeErr != nil:
		return versionEdit{}, changeErr
	case len(errs) > 0:
		return versionEdit{}, errors.Join(errs...)
	case !found:
		return versionEdit{}, fmt.Errorf(
			"%w: no spec in the packages of %s carries //kama:textmod %s",
			ErrNoVersion, moduleDir, id,
		)
	}

	if content != nil {
		ed.content, err = format.Source(content)
		if err != nil {
			return versionEdit{}, fmt.Errorf("format %s: %w", ed.file, err)
		}
	}

	// The missing spec is the error above. Its warning would repeat it.
	ed.warnings = opiter.WrapSeq(slices.Values(rep.warnings)).
		Filter(func(w error) bool { return !errors.Is(w, textmod.ErrUnusedMod) }).
		CollectSlice()

	return ed, nil
}

// apply writes the file holding the new version.
func (ed versionEdit) apply() error {
	if ed.content == nil {
		return nil
	}

	path := filepath.Join(ed.moduleDir, filepath.FromSlash(ed.file))

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	return os.WriteFile(path, ed.content, info.Mode().Perm())
}

// packageErrors joins the errors of loading pkgs. A file that does not
// parse or a pattern go list rejects would leave a tagged spec unseen.
func packageErrors(pkgs []*packages.Package) error {
	var errs []error

	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			errs = append(errs, e)
		}
	})

	return errors.Join(errs...)
}

// reporter collects the warnings of a textmod run.
type reporter struct{ warnings []error }

func (r *reporter) Warn(w error) {
	if w != nil {
		r.warnings = append(r.warnings, w)
	}
}

func (r *reporter) Progress(string) {}
