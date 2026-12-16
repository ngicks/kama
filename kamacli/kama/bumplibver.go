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
	"github.com/ngicks/opiter"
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
//
// The fields other than Done describe the whole run as planned. Done tells
// which of its steps completed, also when BumpLibver returns an error.
type BumpLibverResult struct {
	// Module is the cleaned directory of the module, slash-separated and
	// relative to the repository root. It is empty for the root module.
	Module string
	// Id is the textmod id tagging the version.
	Id string
	// File is the file holding the version, slash-separated and relative to
	// the repository root.
	File string
	// Current is the version before the run and New the version it sets.
	Current, New exver.Version
	// Tag is the tag of New. It is empty when New is a development version
	// that neither Target prerelease nor Target rc produced.
	Tag string
	// Next is the development version set after a final release, when
	// HasNext.
	Next    exver.Version
	HasNext bool
	// Commits are the messages of the commits, in order.
	Commits []string
	// Remote is the remote pushed to. Pushed lists the branch and the tag
	// to push, and is empty when the push is skipped.
	Remote string
	Pushed []string
	// Branch is the branch the commits are on. It is empty when the push is
	// skipped, and on a dry run from a detached HEAD.
	Branch string
	// Warnings are the warnings of textmod, such as an id tagged twice.
	Warnings []error
	// DryRun and NoCommit repeat the options.
	DryRun, NoCommit bool
	// SkipPush tells that the push was skipped.
	SkipPush bool
	// Done lists the steps of Steps that completed, in order. A step that
	// failed is not in it, and no step after it ran.
	Done []Step
}

// Step is one change BumpLibver makes to the repository.
type Step string

const (
	// StepRewrite rewrites the version to New.
	StepRewrite Step = "rewrite"
	// StepStage stages the file rewritten to New.
	StepStage Step = "stage"
	// StepCommit commits the first of Commits.
	StepCommit Step = "commit"
	// StepTag creates the annotated tag Tag on that commit.
	StepTag Step = "tag"
	// StepRewriteNext rewrites the version to Next.
	StepRewriteNext Step = "rewrite-next"
	// StepStageNext stages the file rewritten to Next.
	StepStageNext Step = "stage-next"
	// StepCommitNext commits the second of Commits.
	StepCommitNext Step = "commit-next"
	// StepPush pushes the branch and the tag in one atomic push.
	StepPush Step = "push"
)

// Steps returns the changes res plans, in the order BumpLibver makes them.
func (res BumpLibverResult) Steps() []Step {
	if res.NoCommit {
		return []Step{StepRewrite}
	}

	steps := []Step{StepRewrite, StepStage, StepCommit}

	if res.Tag != "" {
		steps = append(steps, StepTag)
	}

	if res.HasNext {
		steps = append(steps, StepRewriteNext, StepStageNext, StepCommitNext)
	}

	if !res.SkipPush {
		steps = append(steps, StepPush)
	}

	return steps
}

// BumpLibver cuts a release of the Go module at opt.Module.
//
// It finds the version of the module by its mark, the string spec tagged
// //kama:textmod <id>, format="ver" in the packages of the module, and
// computes the new version from it with BumpVersion, or takes opt.Set.
// Unless opt.DryRun or opt.NoCommit is set, it then checks the repository
// as described below and:
//
//  1. rewrites the version to the new version;
//  2. commits "👷: start <tag> development cycle" when the new version is
//     a development version and opt.Target is neither prerelease nor rc,
//     or else
//     commits the release and tags the commit with an annotated tag. The
//     subject of a release commit is "🔖: release <tag>" for a final
//     release, "🔖: release candidate <tag>" for a pre-release whose first
//     identifier is rc or rc and a number, such as rc.1 or rc2.1, and
//     "🔖: experimental <tag>" for every other pre-release;
//  3. after a final release, one without a pre-release, rewrites the
//     version to the next development version and commits "👷: start
//     <tag> development cycle";
//  4. pushes the branch and the tag to the remote in one atomic push unless
//     skip-push is set.
//
// Every check runs before the first change. It requires the repository
// root, a clean work tree, a branch to push and the tag absent locally and,
// when pushing, on the remote. It refuses to run after an unfinished run:
// when HEAD or its parent is a release commit of the module whose tag is
// missing, or, when pushing, whose tag is not on the remote. A dry run
// checks nothing in the repository and contacts no remote.
//
// A step that fails stops the run. BumpLibver undoes nothing: the result
// tells in Done which steps completed.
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
		Module:   module,
		Id:       opt.Config.Id,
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

	if opt.NoCommit {
		if opt.DryRun {
			return res, nil
		}

		return release(ctx, git, dir, moduleDir, res)
	}

	// The prerelease and rc targets cut a version to install and test, so
	// their result is released and tagged with the devel suffix too. The
	// other targets and Set move a development version without publishing
	// it.
	devel := opt.Target != TargetPreRelease && opt.Target != TargetRc &&
		IsDevelVersion(res.New, opt.Config.DevelSuffix)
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
		res.Commits = append(res.Commits, releasePrefix(res.New)+res.Tag)
	}

	if res.HasNext {
		res.Commits = append(res.Commits, startMessage(module, res.Next))
	}

	if !res.SkipPush {
		res.Branch, err = currentBranch(ctx, git, dir)

		switch {
		case err == nil:
			res.Pushed = append(res.Pushed, res.Branch)
		case opt.DryRun:
			// A dry run previews the versions; the branch matters only to
			// a real run, which fails here.
			res.Warnings = append(res.Warnings, err)
		default:
			return res, err
		}

		if res.Tag != "" {
			res.Pushed = append(res.Pushed, res.Tag)
		}
	}

	// A dry run checks nothing in the repository. It previews a release from
	// a dirty work tree too.
	if opt.DryRun {
		return res, nil
	}

	if err := checkRepository(ctx, git, dir, res); err != nil {
		return res, err
	}

	return release(ctx, git, dir, moduleDir, res)
}

// release makes the changes of res.Steps in order and returns res with
// Done listing those that completed. It stops at the first failure and
// undoes nothing.
func release(
	ctx context.Context,
	git Git,
	dir, moduleDir string,
	res BumpLibverResult,
) (BumpLibverResult, error) {
	for _, step := range res.Steps() {
		if err := runStep(ctx, git, dir, moduleDir, res, step); err != nil {
			return res, fmt.Errorf("%s: %w", step, err)
		}

		res.Done = append(res.Done, step)
	}

	return res, nil
}

func runStep(
	ctx context.Context,
	git Git,
	dir, moduleDir string,
	res BumpLibverResult,
	step Step,
) error {
	var err error

	switch step {
	case StepRewrite:
		err = writeVersion(ctx, moduleDir, res.Id, res.New)
	case StepRewriteNext:
		err = writeVersion(ctx, moduleDir, res.Id, res.Next)
	case StepStage, StepStageNext:
		_, err = git(ctx, dir, "add", "--", res.File)
	case StepCommit:
		_, err = git(ctx, dir, "commit", "-m", res.Commits[0])
	case StepCommitNext:
		_, err = git(ctx, dir, "commit", "-m", res.Commits[1])
	case StepTag:
		_, err = git(ctx, dir, "tag", "-a", "-m", res.Tag, "--", res.Tag)
	case StepPush:
		_, err = git(
			ctx,
			dir,
			append([]string{"push", "--atomic", "--", res.Remote}, pushRefs(res)...)...)
	default:
		err = fmt.Errorf("unknown step %q", step)
	}

	return err
}

// pushRefs returns the refspecs of the atomic push: the branch and the tag
// when res has one.
func pushRefs(res BumpLibverResult) []string {
	refs := []string{res.Branch}
	if res.Tag != "" {
		refs = append(refs, "refs/tags/"+res.Tag)
	}

	return refs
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
	if opt.NoCommit && opt.Next != "" {
		return nil, errors.New(
			"--no-commit rewrites the new version only; --next needs the commits",
		)
	}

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

	if opt.Target == TargetRc && opt.Release {
		return nil, errors.New("--target rc excludes --release, which would drop the rc it sets")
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
// tree to be clean, the tag of res, when it has one, to be absent and no
// earlier run to be unfinished. When res pushes, the tag must be absent on
// the remote too.
func checkRepository(ctx context.Context, git Git, dir string, res BumpLibverResult) error {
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

	if res.Tag != "" {
		ok, err := hasTag(ctx, git, dir, res.Tag)
		if err != nil {
			return err
		}

		if ok {
			return fmt.Errorf("the tag %s exists already", res.Tag)
		}
	}

	if err := checkUnfinished(ctx, git, dir, res); err != nil {
		return err
	}

	if res.SkipPush || res.Tag == "" {
		return nil
	}

	ok, err := remoteHasTag(ctx, git, dir, res.Remote, res.Tag)
	if err != nil {
		return err
	}

	if ok {
		return fmt.Errorf("the tag %s exists on %s already", res.Tag, res.Remote)
	}

	return nil
}

// checkUnfinished fails when HEAD or its parent is a release commit of the
// module whose run did not finish: its tag is missing, or, when res pushes,
// its tag is not on the remote. A run that stops after its release commit
// leaves the release commit there. Looking further back would mistake an
// old release the user chose not to push for an unfinished run.
func checkUnfinished(ctx context.Context, git Git, dir string, res BumpLibverResult) error {
	out, err := git(ctx, dir, "log", "-2", "--first-parent", "--format=%H %s")
	if err != nil {
		return err
	}

	for line := range strings.Lines(out) {
		hash, subject, _ := strings.Cut(strings.TrimSpace(line), " ")

		tag, ok := releaseTag(subject)
		if !ok || !isModuleTag(res.Module, tag) {
			continue
		}

		ok, err := hasTag(ctx, git, dir, tag)
		if err != nil {
			return err
		}

		if !ok {
			return fmt.Errorf(
				"the release commit %s of %s has no tag; an earlier run stopped before tagging it. "+
					"Tag it with git tag -a -m %s -- %s %s, or remove the commit",
				hash[:min(len(hash), 12)],
				tag,
				tag,
				tag,
				hash,
			)
		}

		if res.SkipPush {
			return nil
		}

		ok, err = remoteHasTag(ctx, git, dir, res.Remote, tag)
		if err != nil {
			return err
		}

		if !ok {
			return fmt.Errorf(
				"the tag %s is not on %s; an earlier run stopped before its push. "+
					"Push it first with git push --atomic %s %s refs/tags/%s",
				tag, res.Remote, res.Remote, res.Branch, tag,
			)
		}

		return nil
	}

	return nil
}

// isModuleTag reports whether tag is a tag of the module: <module>/<version>,
// or <version> for the root module, with a full version.
func isModuleTag(module, tag string) bool {
	v := tag

	if module != "" {
		var ok bool
		if v, ok = strings.CutPrefix(tag, module+"/"); !ok {
			return false
		}
	}

	_, err := parseFullVersion(v)

	return err == nil
}

func hasTag(ctx context.Context, git Git, dir, tag string) (bool, error) {
	out, err := git(ctx, dir, "tag", "--list", "--", tag)
	if err != nil {
		return false, err
	}

	return strings.TrimSpace(out) != "", nil
}

// remoteHasTag asks remote for refs/tags/<tag>. ls-remote matches its
// pattern against the tail of each ref, so the output is compared by the
// exact ref name.
func remoteHasTag(ctx context.Context, git Git, dir, remote, tag string) (bool, error) {
	ref := "refs/tags/" + tag

	out, err := git(ctx, dir, "ls-remote", "--tags", "--", remote, ref)
	if err != nil {
		return false, fmt.Errorf("look up the tag %s on %s: %w", tag, remote, err)
	}

	found := opiter.WrapSeq(strings.Lines(out)).
		ContainsFunc(
			func(line string) bool { return strings.HasSuffix(strings.TrimSpace(line), "\t"+ref) },
		)

	return found, nil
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

// The prefixes start the subject of a release commit, followed by the tag.
const (
	finalPrefix        = "🔖: release "
	candidatePrefix    = "🔖: release candidate "
	experimentalPrefix = "🔖: experimental "
)

// releasePrefix returns the prefix of the release commit of v: finalPrefix
// without a pre-release, candidatePrefix for a release candidate and
// experimentalPrefix for every other pre-release.
func releasePrefix(v exver.Version) string {
	switch {
	case v.PreRelease() == "":
		return finalPrefix
	case isReleaseCandidate(v):
		return candidatePrefix
	default:
		return experimentalPrefix
	}
}

// isReleaseCandidate reports whether the first dot-separated identifier of
// the pre-release of v is rc, or rc followed by digits: rc, rc.1, rc2 and
// rc2.1 are release candidates, and rcx.1 is not.
func isReleaseCandidate(v exver.Version) bool {
	first, _, _ := strings.Cut(v.PreRelease(), ".")

	digits, ok := strings.CutPrefix(first, "rc")

	return ok && strings.Trim(digits, "0123456789") == ""
}

// releaseTag returns what follows the prefix of a release commit in
// subject, and false when subject starts with none. candidatePrefix comes
// before finalPrefix, which is its prefix.
func releaseTag(subject string) (string, bool) {
	for _, prefix := range []string{candidatePrefix, finalPrefix, experimentalPrefix} {
		if tag, ok := strings.CutPrefix(subject, prefix); ok {
			return tag, true
		}
	}

	return "", false
}

func startMessage(module string, v exver.Version) string {
	return "👷: start " + withPrefix(module, v) + " development cycle"
}
