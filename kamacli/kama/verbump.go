package kama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/opiter"
	"golang.org/x/mod/semver"
)

// VerBumpOption configures VerBump.
type VerBumpOption struct {
	// Dir is the base directory. Empty means the working directory. It must
	// be inside a git work tree.
	Dir string
	// Modules are the directories of the modules to bump, relative to Dir.
	// Empty means every updated module with a version mark and every module
	// with a mark depending on one, directly or transitively.
	Modules []string
	// Input is a version document, as VerLs results are written by
	// MarshalVerDoc: the document itself when it starts with {, the
	// standard input when it is -, else the path of a file below Dir. Only
	// its modules are bumped. It excludes Modules.
	Input string
	// Stdin is read for the Input -. It is os.Stdin when nil.
	Stdin io.Reader
	// Target is the component to bump.
	Target Target
	// Release drops the pre-release and the build metadata after Target is
	// bumped.
	Release bool
	// MaxDepth is how many directories below Dir go.mod is looked for. Zero
	// means DefaultMaxDepth.
	MaxDepth int
	// DryRun plans the bumps and changes nothing.
	DryRun bool
	// NoCommit rewrites the versions and does nothing else.
	NoCommit bool
	// Config holds the id, the devel suffix, the remote and skip-push.
	Config VerConfig
	// Git runs git. It is ExecGit() when nil.
	Git Git
	// Go runs the go command. It is ExecGo() when nil.
	Go Go
}

// VerBumpResult tells what VerBump did, or would do on a dry run.
type VerBumpResult struct {
	// Modules are the bumps, in the order VerBump makes them.
	Modules []ModuleBump
	// Finished is how many of Modules completed every step. When VerBump
	// returns an error after a module started, Modules[Finished] is the
	// module that stopped.
	Finished int
	// Skipped are the modules of the input whose version is set already.
	Skipped []VerSkip
	// Warnings are the warnings of the run, such as a selected module
	// without a version mark.
	Warnings []error
	// DryRun, NoCommit and SkipPush repeat the options.
	DryRun, NoCommit, SkipPush bool
	// Target, Release and Config repeat the options, so a report can tell
	// the command continuing a stopped run.
	Target  Target
	Release bool
	Config  VerConfig
}

// VerSkip is a module of the input VerBump left alone.
type VerSkip struct {
	// Dir is the key of the module in the input.
	Dir string
	// Version is the version the input asks for, which the module has.
	Version string
}

// Stopped returns the module that stopped and the modules not started, when
// a module of res did not finish.
func (res VerBumpResult) Stopped() (ModuleBump, []ModuleBump, bool) {
	if res.Finished >= len(res.Modules) {
		return ModuleBump{}, nil, false
	}

	return res.Modules[res.Finished], res.Modules[res.Finished+1:], true
}

// VerBump bumps the versions of Go modules of the repository, dependencies
// first.
//
// Each module is bumped by its version mark as VerLs reads it. The version
// a bump starts from is the greater of the version in the mark and the
// highest tag of the module. opt.Target and opt.Release compute the new
// version. An entry of opt.Input with a ver and without update gives the
// new version instead; an entry without a ver or with update true is
// bumped by opt.Target and opt.Release. An entry with a ver, without
// update, whose ver is the version of the module, the one in its mark or
// its highest tag is skipped. A document of such entries alone can be
// given again after a run stopped and the stopped module was finished by
// hand. An entry bumped by the flags would be bumped again, so a run with
// one is continued by finishing or undoing the stopped module and bumping
// the modules not started.
//
// Unless opt.DryRun or opt.NoCommit is set, VerBump refuses an unfinished
// run of any module found, also when nothing is selected: HEAD or its parent
// is a release commit whose tag is missing or, when pushing, not on the
// remote. Then it checks every module bumped before the first change: a
// clean work tree, a branch to push, and the tags absent locally and, when
// pushing, on the remote. Then for each module it:
//
//  1. moves its requirements on in-repo dependencies with one go get and
//     one go mod tidy run with GOWORK=off, and commits them in one commit
//     "📦(<module>): pin <dependency> at <version>, ...", dependencies
//     first. A dependency bumped earlier in
//     the run is pinned at its new tag, or at its last commit when its bump
//     made no tag. A dependency with a version mark whose highest tag is
//     greater than the version required is pinned at that tag, which must
//     be on the remote. A dependency without a version mark that changed
//     after the commit its pseudo-version names is pinned to the last
//     commit touching it, when that commit is on the remote branch;
//  2. rewrites the version and commits "👷: start <tag> development cycle"
//     for a development version, or else commits the release and tags it
//     with an annotated tag. The subject of a release commit is
//     "🔖: release <tag>" for a final release, "🔖: release candidate <tag>"
//     for a pre-release whose first identifier is rc or rc and a number,
//     and "🔖: experimental <tag>" for every other pre-release;
//  3. after a final release, rewrites the version to the next development
//     version, the patch incremented with the devel suffix, and commits
//     "👷: start <tag> development cycle";
//  4. pushes the branch and the tag to the remote in one atomic push unless
//     skip-push is set.
//
// A new version from opt.Target is a development version when its
// pre-release is the devel suffix or starts with it and a dot, and Target
// is neither prerelease nor rc. A version from the input is a development
// version when its pre-release is exactly the devel suffix.
//
// A step that fails stops the run. VerBump undoes nothing: the result tells
// which modules finished and which steps of the stopped module completed.
func VerBump(ctx context.Context, opt VerBumpOption) (VerBumpResult, error) {
	git := opt.Git
	if git == nil {
		git = ExecGit()
	}

	gocmd := opt.Go
	if gocmd == nil {
		gocmd = ExecGo()
	}

	res := VerBumpResult{
		DryRun:   opt.DryRun,
		NoCommit: opt.NoCommit,
		SkipPush: opt.Config.SkipPush,
		Target:   opt.Target,
		Release:  opt.Release,
		Config:   opt.Config,
	}

	if err := validateConfig(opt.Config); err != nil {
		return res, err
	}

	if opt.Input != "" && len(opt.Modules) > 0 {
		return res, errors.New("--input excludes module directories")
	}

	change, err := targetChange(opt.Target, opt.Release)
	if err != nil {
		return res, err
	}

	w, err := openWorkspace(ctx, opt.Dir, git)
	if err != nil {
		return res, err
	}
	defer w.Close()

	p := planner{opt: opt, w: w, change: change}

	res, err = p.plan(ctx, res)
	if err != nil || opt.DryRun {
		return res, err
	}

	// --no-commit is how a stopped run is finished by hand, which happens
	// while HEAD is a release commit whose push is missing.
	if opt.NoCommit {
		return p.run(ctx, res, gocmd)
	}

	// Every module is checked, also the ones skipped or not selected, so a
	// run with nothing to do still tells of a release whose push failed.
	if err := p.checkUnfinished(ctx); err != nil {
		return res, err
	}

	if len(res.Modules) == 0 {
		return res, nil
	}

	res, err = p.check(ctx, res)
	if err != nil {
		return res, err
	}

	return p.run(ctx, res, gocmd)
}

// planner plans and runs one VerBump.
type planner struct {
	opt    VerBumpOption
	w      workspace
	change func(exver.Version) (exver.Version, error)
	mods   []goModule
	// dirs are the directories of every module found, excluded ones too.
	dirs []string
	// branch is the branch to push. It is empty when nothing is pushed.
	branch string
}

// checkUnfinished runs checkUnfinished for every module found.
func (p *planner) checkUnfinished(ctx context.Context) error {
	for _, m := range p.mods {
		b := ModuleBump{
			Module:   p.w.repoDir(m.dir),
			Remote:   p.opt.Config.Remote,
			Branch:   p.branch,
			SkipPush: p.opt.Config.SkipPush,
		}

		if err := checkUnfinished(ctx, p.w.git, p.w.top, b); err != nil {
			return fmt.Errorf("%s: %w", m.dir, err)
		}
	}

	return nil
}

func (p *planner) plan(ctx context.Context, res VerBumpResult) (VerBumpResult, error) {
	var (
		entries map[string]VerEntry
		names   []string
	)

	if p.opt.Input != "" {
		b, err := readVerInput(p.w, p.opt.Input, p.opt.Stdin)
		if err != nil {
			return res, err
		}

		raw, warnings, err := ParseVerDoc(b)
		if err != nil {
			return res, err
		}

		res.Warnings = append(res.Warnings, warnings...)

		entries = map[string]VerEntry{}
		given := map[string]string{}

		for _, k := range slices.Sorted(maps.Keys(raw)) {
			key, err := p.w.key(k)
			if err != nil {
				return res, fmt.Errorf("the version document: %w", err)
			}

			if prev, ok := given[key]; ok {
				return res, fmt.Errorf(
					"the version document: the keys %q and %q name the same module %s",
					prev, k, key,
				)
			}

			given[key] = k
			entries[key] = raw[k]
			names = append(names, key)
		}
	} else {
		for _, d := range p.opt.Modules {
			key, err := p.w.key(d)
			if err != nil {
				return res, err
			}

			names = append(names, key)
		}
	}

	slices.Sort(names)

	scan, err := scanModules(p.w, names, p.opt.MaxDepth, p.opt.Config.Exclude)
	if err != nil {
		return res, err
	}

	p.mods, p.dirs = scan.mods, scan.dirs
	mods := scan.mods

	res.Warnings = append(res.Warnings, scan.warnings...)

	states := map[string]moduleState{}
	describe := func(m goModule) (moduleState, error) {
		if st, ok := states[m.dir]; ok {
			return st, nil
		}

		st, err := describeModule(ctx, p.w, p.dirs, m, p.opt.Config.Id)
		if err != nil {
			return st, err
		}

		res.Warnings = append(res.Warnings, st.Warnings...)
		states[m.dir] = st

		return st, nil
	}

	selected, err := p.selectModules(names, entries, describe)
	if err != nil {
		return res, err
	}

	planned := map[string]int{}

	for _, m := range mods {
		if !slices.Contains(selected, m.dir) {
			continue
		}

		st, err := describe(m)
		if err != nil {
			return res, err
		}

		if !st.HasSrc {
			res.Warnings = append(
				res.Warnings,
				fmt.Errorf("%s has no version mark; skipped", m.dir),
			)

			continue
		}

		b, skip, err := p.planModule(st, entries)
		if err != nil {
			return res, err
		}

		if skip != nil {
			res.Skipped = append(res.Skipped, *skip)
			continue
		}

		if entry, ok := entries[m.dir]; ok && entry.Deps != nil &&
			!slices.Equal(slices.Sorted(slices.Values(entry.Deps)), m.deps) {
			res.Warnings = append(res.Warnings, fmt.Errorf(
				"the version document: deps of %s are %v, but its go.mod requires %v",
				m.dir, entry.Deps, m.deps,
			))
		}

		if !p.opt.NoCommit {
			var warnings []error

			b, warnings, err = p.planPins(ctx, b, m, planned, res.Modules, describe)
			res.Warnings = append(res.Warnings, warnings...)

			if err != nil {
				return res, err
			}
		}

		_, statErr := p.w.root.Stat(filepath.FromSlash(path.Join(m.dir, "go.sum")))
		b.GoSum = statErr == nil

		planned[m.dir] = len(res.Modules)
		res.Modules = append(res.Modules, b)
	}

	if p.opt.NoCommit || p.opt.Config.SkipPush {
		return res, nil
	}

	branch, err := currentBranch(ctx, p.w.git, p.w.top)
	p.branch = branch

	switch {
	case err == nil:
	case p.opt.DryRun:
		// A dry run previews the versions; the branch matters only to a
		// real run, which fails here.
		res.Warnings = append(res.Warnings, err)
	default:
		return res, err
	}

	for i, b := range res.Modules {
		b.Branch = branch
		if branch != "" {
			b.Pushed = append(b.Pushed, branch)
		}

		if b.Tag != "" {
			b.Pushed = append(b.Pushed, b.Tag)
		}

		res.Modules[i] = b
	}

	if p.opt.DryRun && slices.ContainsFunc(res.Modules, hasUnmarkedPin) {
		res.Warnings = append(res.Warnings, errors.New(
			"a dry run does not check whether the commits pinned for modules "+
				"without a version mark are on the remote; a run drops a pin whose commit is not",
		))
	}

	return res, nil
}

func hasUnmarkedPin(b ModuleBump) bool {
	return slices.ContainsFunc(b.Pins, func(p Pin) bool { return p.Unmarked })
}

// selectModules returns the directories of the modules to bump: names, or
// with neither names nor entries, every updated module with a version mark
// and every module with a mark depending on a selected one.
func (p *planner) selectModules(
	names []string,
	entries map[string]VerEntry,
	describe func(goModule) (moduleState, error),
) ([]string, error) {
	if len(names) > 0 || entries != nil {
		return names, nil
	}

	// affected holds the selected modules and the modules depending on one,
	// marked or not: a module without a mark passes the change on to its
	// dependents. Only a module with a mark starts a change. A module
	// without one never gets a tag, so it is always updated, and its changes
	// reach its dependents through the pins at its last commit.
	affected := map[string]bool{}

	var selected []string

	for _, m := range p.mods {
		st, err := describe(m)
		if err != nil {
			return nil, err
		}

		if (st.HasSrc && st.Updated) ||
			slices.ContainsFunc(m.deps, func(d string) bool { return affected[d] }) {
			affected[m.dir] = true

			if st.HasSrc {
				selected = append(selected, m.dir)
			}
		}
	}

	return selected, nil
}

// planModule plans the bump of the module of st without its pins. It
// returns a skip instead when the input asks for the version the module
// has.
func (p *planner) planModule(
	st moduleState,
	entries map[string]VerEntry,
) (ModuleBump, *VerSkip, error) {
	cur, _ := st.Ver()

	b := ModuleBump{
		Dir:      st.Dir,
		Module:   st.Module,
		Path:     st.Path,
		Id:       p.opt.Config.Id,
		File:     st.SrcFile,
		Current:  cur,
		Remote:   p.opt.Config.Remote,
		NoCommit: p.opt.NoCommit,
		SkipPush: p.opt.Config.SkipPush,
	}

	entry := entries[st.Dir]

	var devel bool

	if entry.Ver != "" && !entry.Update {
		// exver accepts a version without the v, which no Go module
		// version or tag of this tool lacks.
		if !strings.HasPrefix(entry.Ver, "v") {
			return b, nil, fmt.Errorf(
				"the version document: %s: ver %s: want a leading v", st.Dir, entry.Ver,
			)
		}

		v, err := parseFullVersion(entry.Ver)
		if err != nil {
			return b, nil, fmt.Errorf(
				"the version document: %s: ver %s: %w",
				st.Dir,
				entry.Ver,
				err,
			)
		}

		// After a final release the mark holds the next development
		// version, greater than the release. Comparing with the mark and
		// the tag too skips the entry when its document is given again.
		if v.String() == cur.String() ||
			(st.HasSrc && v.String() == st.Src.String()) ||
			(st.HasVcs && v.String() == st.Vcs.String()) {
			return b, &VerSkip{Dir: st.Dir, Version: v.String()}, nil
		}

		b.New = v
		b.Explicit = true
		devel = v.PreRelease() == p.opt.Config.DevelSuffix
	} else {
		if p.change == nil {
			if entries != nil {
				return b, nil, fmt.Errorf(
					"the version document asks to bump %s by --target or --release; give one",
					st.Dir,
				)
			}

			return b, nil, errors.New("give --target or --release")
		}

		next, err := p.change(cur)
		if err != nil {
			return b, nil, fmt.Errorf("%s: %w", st.Dir, err)
		}

		b.New = next

		// The prerelease and rc targets cut a version to install and test,
		// so their result is released and tagged with the devel suffix too.
		// The other targets move a development version without publishing
		// it.
		devel = p.opt.Target != TargetPreRelease && p.opt.Target != TargetRc &&
			IsDevelVersion(next, p.opt.Config.DevelSuffix)
	}

	if !st.tv.sets(b.New) {
		return b, nil, fmt.Errorf("the version in %s is %s already", b.File, st.Src)
	}

	b, err := planRelease(b, devel, p.opt.Config.DevelSuffix)

	return b, nil, err
}

// planPins adds to b the pins of the module m. The pins follow from the
// state of the repository, not from what the run did before, so a run
// continuing a stopped one pins what the stopped run would have:
//
//   - a dependency planned earlier in the run is pinned at its new tag, or
//     at its last commit when its bump makes no tag;
//   - a dependency with a version mark whose highest tag is greater than the
//     version m requires is pinned at that tag;
//   - a dependency without a version mark whose files changed after the
//     commit m requires it at is pinned at its last commit touching them.
//
// The warnings tell of the pins of dependencies without a mark it leaves
// out.
func (p *planner) planPins(
	ctx context.Context,
	b ModuleBump,
	m goModule,
	planned map[string]int,
	bumps []ModuleBump,
	describe func(goModule) (moduleState, error),
) (ModuleBump, []error, error) {
	var warnings []error

	for _, d := range m.deps {
		if i, ok := planned[d]; ok {
			dep := bumps[i]

			pin := Pin{Dir: dep.Dir, Module: dep.Module, Path: dep.Path}
			if dep.Tag != "" {
				pin.Version = dep.New.String()

				if !semver.IsValid(pin.Version) {
					return b, warnings, fmt.Errorf(
						"%s pins %s, whose new version %s is no Go module version",
						m.dir, d, pin.Version,
					)
				}
			}

			if p.opt.Config.SkipPush {
				return b, warnings, fmt.Errorf(
					"--skip-push: %s pins %s bumped in this run, which go get can fetch only "+
						"from the remote",
					m.dir, d,
				)
			}

			b.Pins = append(b.Pins, pin)

			continue
		}

		depMod, ok := opiter.SlicesValues(p.mods).
			Filter(func(x goModule) bool { return x.dir == d }).
			First().
			Unpack()
		if !ok {
			continue
		}

		st, err := describe(depMod)
		if err != nil {
			return b, warnings, err
		}

		if st.HasSrc {
			if pin, ok := stalePin(m, depMod, st); ok {
				b.Pins = append(b.Pins, pin)
			}

			continue
		}

		pin, ok, err := unmarkedPin(ctx, p.w, p.dirs, m, depMod)
		if err != nil {
			warnings = append(warnings, err)
			continue
		}

		if !ok {
			continue
		}

		if p.opt.Config.SkipPush {
			warnings = append(warnings, fmt.Errorf(
				"%s: %s changed after the commit %s requires it at; "+
					"--skip-push leaves the requirement, since the pin needs the remote",
				m.dir, d, m.dir,
			))

			continue
		}

		b.Pins = append(b.Pins, pin)
	}

	// m.deps runs by directory; the subject of the pin commit lists the
	// dependencies in the order they are bumped.
	order := func(pin Pin) int {
		return slices.IndexFunc(p.mods, func(x goModule) bool { return x.dir == pin.Dir })
	}

	slices.SortStableFunc(b.Pins, func(x, y Pin) int { return cmp.Compare(order(x), order(y)) })

	return b, warnings, nil
}

// check runs every check of the repository before the first change. It
// drops a pin of a module without a version mark whose commit is not on the
// remote branch, with a warning.
func (p *planner) check(ctx context.Context, res VerBumpResult) (VerBumpResult, error) {
	git := p.w.git
	top := p.w.top

	if err := checkClean(ctx, git, top); err != nil {
		return res, err
	}

	var remoteHead string

	for i, b := range res.Modules {
		if err := checkModule(ctx, git, top, b); err != nil {
			return res, fmt.Errorf("%s: %w", b.Dir, err)
		}

		if err := checkStalePins(ctx, git, top, b); err != nil {
			return res, fmt.Errorf("%s: %w", b.Dir, err)
		}

		if !hasUnmarkedPin(b) {
			continue
		}

		if remoteHead == "" {
			hash, ok, err := remoteRef(ctx, git, top, b.Remote, "refs/heads/"+b.Branch)
			if err != nil {
				return res, fmt.Errorf("look up the branch %s on %s: %w", b.Branch, b.Remote, err)
			}

			if !ok {
				hash = "-"
			}

			remoteHead = hash
		}

		var pins []Pin

		for _, pin := range b.Pins {
			if pin.Unmarked && !p.onRemote(ctx, pin.Version, remoteHead) {
				res.Warnings = append(res.Warnings, fmt.Errorf(
					"%s: the last commit %s of %s is not on %s %s; the requirement is left",
					b.Dir, pin.Version, pin.Dir, b.Remote, b.Branch,
				))

				continue
			}

			pins = append(pins, pin)
		}

		b.Pins = pins
		res.Modules[i] = b
	}

	return res, nil
}

// checkStalePins requires the tag of every stale pin of b on the remote,
// where go get fetches it from. skip-push contacts no remote and leaves the
// failure to go get.
func checkStalePins(ctx context.Context, git Git, top string, b ModuleBump) error {
	if b.SkipPush {
		return nil
	}

	for _, pin := range b.Pins {
		if !pin.Stale {
			continue
		}

		tag := pin.Version
		if pin.Module != "" {
			tag = pin.Module + "/" + tag
		}

		ok, err := remoteHasTag(ctx, git, top, b.Remote, tag)
		if err != nil {
			return err
		}

		if !ok {
			return fmt.Errorf(
				"the pin of %s needs the tag %s on %s; push it first with git push %s refs/tags/%s",
				pin.Dir, tag, b.Remote, b.Remote, tag,
			)
		}
	}

	return nil
}

// onRemote reports whether commit is an ancestor of remoteHead, the head of
// the remote branch, which is "-" when the remote has no such branch. A
// remote head that is not fetched yet counts as not containing commit.
func (p *planner) onRemote(ctx context.Context, commit, remoteHead string) bool {
	if remoteHead == "-" {
		return false
	}

	_, err := p.w.git(ctx, p.w.top, "merge-base", "--is-ancestor", commit, remoteHead)

	return err == nil
}

// run makes the changes of every module in order.
func (p *planner) run(ctx context.Context, res VerBumpResult, gocmd Go) (VerBumpResult, error) {
	for i, b := range res.Modules {
		pins := slices.Clone(b.Pins)

		for j, pin := range pins {
			if pin.Version != "" {
				continue
			}

			dep, ok := opiter.SlicesValues(res.Modules[:i]).
				Filter(func(x ModuleBump) bool { return x.Dir == pin.Dir }).
				First().
				Unpack()
			if !ok || dep.Commit == "" {
				return res, fmt.Errorf("%s: no commit of %s to pin", b.Dir, pin.Dir)
			}

			pins[j].Version = dep.Commit
		}

		b.Pins = pins

		env := releaseEnv{
			git:       p.w.git,
			gocmd:     gocmd,
			top:       p.w.top,
			moduleDir: p.w.absDir(b.Dir),
			hasGoSum: func() bool {
				_, err := p.w.root.Stat(filepath.FromSlash(path.Join(b.Dir, "go.sum")))
				return err == nil
			},
		}

		b, err := release(ctx, env, b)
		res.Modules[i] = b

		if err != nil {
			return res, err
		}

		res.Finished++
	}

	return res, nil
}
