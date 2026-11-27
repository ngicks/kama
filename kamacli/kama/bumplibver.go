package kama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/ngicks/go-common/exver"
)

// BumpLibverOption configures BumpLibver.
type BumpLibverOption struct {
	// Dir is the root of the git repository. Empty means the working
	// directory.
	Dir string
	// Module is the directory of the Go module to release, slash-separated
	// and relative to Dir. Empty means the module at Dir. The tag of a
	// module in a subdirectory is prefixed with it: sub/v1.2.0.
	Module string
	// Target is the component to bump.
	Target Target
	// Release drops the pre-release and the build metadata after Target is
	// bumped.
	Release bool
	// Set is the new version, given instead of Target and Release.
	Set string
	// Next is the development version after a final release. Empty means
	// the patch incremented, with the devel suffix.
	Next string
	// DryRun computes the versions and the steps and changes nothing.
	DryRun bool
	// NoCommit rewrites the version and does nothing else.
	NoCommit bool
	// Config holds the id, the devel suffix, the remote and skip-push.
	Config BumpLibverConfig
	// Git runs git. It is ExecGit() when nil.
	Git Git
}

// BumpLibverResult tells what BumpLibver did, or would do on a dry run.
type BumpLibverResult struct {
	// File is the file holding the version, slash-separated and relative to
	// the repository root.
	File string
	// Current is the version before the run and New the version it sets.
	Current, New exver.Version
	// Tag is the tag of New, or empty when New is a development version.
	Tag string
	// Next is the development version set after a final release, when
	// HasNext.
	Next    exver.Version
	HasNext bool
	// Commits are the messages of the commits, in order.
	Commits []string
	// Remote is the remote Pushed went to. Pushed lists the branch and the
	// tag pushed, and is empty when the push is skipped.
	Remote string
	Pushed []string
	// Branch is the branch the commits are on.
	Branch string
	// Warnings are the warnings of textmod, such as an id tagged twice.
	Warnings []error
	// DryRun and NoCommit repeat the options.
	DryRun, NoCommit bool
	// SkipPush tells that the push was skipped.
	SkipPush bool
}

// BumpLibver cuts a release of the Go module at opt.Module.
//
// It finds the version of the module by its mark, the string spec tagged
// //kama:textmod <id>, format="ver" in the packages of the module, and
// computes the new version from it with BumpVersion, or takes opt.Set.
// Unless opt.DryRun or opt.NoCommit is set, it then requires the
// repository root, a clean work tree and an absent tag, and:
//
//  1. rewrites the version to the new version;
//  2. commits "👷: start <tag> development cycle" when the new version is
//     a development version, or else commits "🔖: release <tag>" and tags
//     the commit with an annotated tag;
//  3. after a final release, one without a pre-release, rewrites the
//     version to the next development version and commits "👷: start
//     <tag> development cycle";
//  4. pushes the branch and the tag to the remote unless skip-push is set.
//
// Every check runs before the first change.
func BumpLibver(ctx context.Context, opt BumpLibverOption) (BumpLibverResult, error) {
	git := opt.Git
	if git == nil {
		git = ExecGit()
	}

	if err := validateConfig(opt.Config); err != nil {
		return BumpLibverResult{}, err
	}

	dir := cmp.Or(opt.Dir, ".")

	module, err := modulePath(opt.Module)
	if err != nil {
		return BumpLibverResult{}, err
	}

	change, err := versionChange(opt)
	if err != nil {
		return BumpLibverResult{}, err
	}

	moduleDir := filepath.Join(dir, filepath.FromSlash(module))

	tv, err := readVersion(ctx, moduleDir, opt.Config.Id)
	if err != nil {
		return BumpLibverResult{}, err
	}

	next, err := change(tv.current)
	if err != nil {
		return BumpLibverResult{}, err
	}

	res := BumpLibverResult{
		File:     path.Join(module, tv.record.File),
		Current:  tv.current,
		New:      next,
		Remote:   opt.Config.Remote,
		Warnings: tv.warnings,
		DryRun:   opt.DryRun,
		NoCommit: opt.NoCommit,
		SkipPush: opt.Config.SkipPush,
	}

	if !tv.sets(next) {
		return res, fmt.Errorf("the version in %s is %s already", res.File, tv.current)
	}

	if opt.NoCommit && !opt.DryRun {
		return res, writeVersion(ctx, moduleDir, opt.Config.Id, res.New)
	}

	devel := IsDevelVersion(res.New, opt.Config.DevelSuffix)
	if !devel {
		res.Tag = withPrefix(module, res.New)
	}

	if res.New.PreRelease() == "" {
		res.Next, err = nextVersion(res.New, opt)
		if err != nil {
			return res, err
		}

		res.HasNext = true
	} else if opt.Next != "" {
		return res, fmt.Errorf("--next %s: %s is no final release", opt.Next, res.New)
	}

	if devel {
		res.Commits = append(res.Commits, startMessage(module, res.New))
	} else {
		res.Commits = append(res.Commits, "🔖: release "+res.Tag)
	}

	if res.HasNext {
		res.Commits = append(res.Commits, startMessage(module, res.Next))
	}

	if opt.NoCommit {
		res.Commits = nil
		return res, nil
	}

	// A dry run checks nothing in the repository. It previews a release from
	// a dirty work tree too.
	if !opt.DryRun {
		if err := checkRepository(ctx, git, dir, res.Tag); err != nil {
			return res, err
		}
	}

	if !opt.Config.SkipPush {
		res.Branch, err = currentBranch(ctx, git, dir)
		if err != nil {
			return res, err
		}

		res.Pushed = append(res.Pushed, res.Branch)
		if res.Tag != "" {
			res.Pushed = append(res.Pushed, res.Tag)
		}
	}

	if opt.DryRun {
		return res, nil
	}

	return res, release(ctx, git, dir, moduleDir, opt, res)
}

// release makes the changes res describes.
func release(
	ctx context.Context,
	git Git,
	dir, moduleDir string,
	opt BumpLibverOption,
	res BumpLibverResult,
) error {
	id := opt.Config.Id

	if err := commitVersion(
		ctx,
		git,
		dir,
		moduleDir,
		id,
		res.New,
		res.File,
		res.Commits[0],
	); err != nil {
		return err
	}

	if res.Tag != "" {
		if _, err := git(ctx, dir, "tag", "-a", "-m", res.Tag, "--", res.Tag); err != nil {
			return err
		}
	}

	if res.HasNext {
		if err := commitVersion(
			ctx,
			git,
			dir,
			moduleDir,
			id,
			res.Next,
			res.File,
			res.Commits[1],
		); err != nil {
			return err
		}
	}

	if opt.Config.SkipPush {
		return nil
	}

	if _, err := git(ctx, dir, "push", "--", res.Remote, res.Branch); err != nil {
		return err
	}

	if res.Tag != "" {
		if _, err := git(ctx, dir, "push", "--", res.Remote, "refs/tags/"+res.Tag); err != nil {
			return err
		}
	}

	return nil
}

func commitVersion(
	ctx context.Context,
	git Git,
	dir, moduleDir, id string,
	v exver.Version,
	file, msg string,
) error {
	if err := writeVersion(ctx, moduleDir, id, v); err != nil {
		return err
	}

	if _, err := git(ctx, dir, "add", "--", file); err != nil {
		return err
	}

	_, err := git(ctx, dir, "commit", "-m", msg)

	return err
}

// validateConfig requires the settings that decide whether a version is a
// development version and what git is handed. An empty devel suffix would
// make every final release a development version.
func validateConfig(cfg BumpLibverConfig) error {
	var errs []error

	if cfg.Id == "" {
		errs = append(errs, errors.New("the id is empty; set --id or bump_libver.id"))
	}

	if err := validateDevelSuffix(cfg.DevelSuffix); err != nil {
		errs = append(errs, fmt.Errorf("%w; set --devel-suffix or bump_libver.devel_suffix", err))
	}

	switch {
	case cfg.Remote == "":
		errs = append(errs, errors.New("the remote is empty; set --remote or bump_libver.remote"))
	case strings.HasPrefix(cfg.Remote, "-"):
		errs = append(errs, fmt.Errorf("the remote %q starts with a hyphen", cfg.Remote))
	}

	return errors.Join(errs...)
}

// versionChange returns the function computing the new version from the
// current one, as opt asks for it.
func versionChange(opt BumpLibverOption) (func(exver.Version) (exver.Version, error), error) {
	if opt.Set != "" {
		if opt.Target != TargetNone || opt.Release {
			return nil, errors.New("--set excludes --target and --release")
		}

		v, err := parseFullVersion(opt.Set)
		if err != nil {
			return nil, fmt.Errorf("--set %s: %w", opt.Set, err)
		}

		return func(exver.Version) (exver.Version, error) { return v, nil }, nil
	}

	if opt.Target == TargetNone && !opt.Release {
		return nil, errors.New("give --target, --release or --set")
	}

	return func(cur exver.Version) (exver.Version, error) {
		return BumpVersion(cur, opt.Target, opt.Release)
	}, nil
}

func nextVersion(v exver.Version, opt BumpLibverOption) (exver.Version, error) {
	if opt.Next == "" {
		return NextDevelVersion(v, opt.Config.DevelSuffix)
	}

	next, err := parseFullVersion(opt.Next)
	if err != nil {
		return exver.Version{}, fmt.Errorf("--next %s: %w", opt.Next, err)
	}

	if !IsDevelVersion(next, opt.Config.DevelSuffix) {
		return exver.Version{}, fmt.Errorf(
			"--next %s: no development version; its pre-release must be %q or start with %q",
			opt.Next, opt.Config.DevelSuffix, opt.Config.DevelSuffix+".",
		)
	}

	return next, nil
}

// parseFullVersion parses s and requires the major, minor and patch
// components a Go module version has.
func parseFullVersion(s string) (exver.Version, error) {
	v, err := exver.Parse(s)
	if err != nil {
		return exver.Version{}, err
	}

	if v.Core().Len() < 3 {
		return exver.Version{}, errors.New("want major, minor and patch")
	}

	return v, nil
}

// checkRepository requires dir to be the root of the work tree, the work
// tree to be clean and tag, when not empty, to be absent.
func checkRepository(ctx context.Context, git Git, dir, tag string) error {
	prefix, err := git(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}

	if p := strings.TrimSpace(prefix); p != "" {
		return fmt.Errorf("%s is %s in its repository; run from the repository root", dir, p)
	}

	status, err := git(ctx, dir, "status", "--porcelain")
	if err != nil {
		return err
	}

	if strings.TrimSpace(status) != "" {
		return errors.New("the work tree is dirty; commit or stash first")
	}

	if tag == "" {
		return nil
	}

	tags, err := git(ctx, dir, "tag", "--list", "--", tag)
	if err != nil {
		return err
	}

	if strings.TrimSpace(tags) != "" {
		return fmt.Errorf("the tag %s exists already", tag)
	}

	return nil
}

func currentBranch(ctx context.Context, git Git, dir string) (string, error) {
	out, err := git(ctx, dir, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "", fmt.Errorf("find the branch to push: %w", err)
	}

	return strings.TrimSpace(out), nil
}

// modulePath cleans the slash-separated module directory. It must stay
// inside the repository.
func modulePath(module string) (string, error) {
	if module == "" {
		return "", nil
	}

	p := path.Clean(module)
	if p == "." {
		return "", nil
	}

	// git would read a tag or a path starting with a hyphen as an option.
	if strings.HasPrefix(p, "-") {
		return "", fmt.Errorf("module directory %q starts with a hyphen", module)
	}

	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return "", fmt.Errorf("module directory %q leaves the repository", module)
	}

	return p, nil
}

func withPrefix(module string, v exver.Version) string {
	if module == "" {
		return v.String()
	}

	return module + "/" + v.String()
}

func startMessage(module string, v exver.Version) string {
	return "👷: start " + withPrefix(module, v) + " development cycle"
}
