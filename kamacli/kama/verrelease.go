package kama

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/opiter"
)

// ModuleBump tells what VerBump does, or would do on a dry run, to one
// module.
//
// The fields other than Done and Commit describe the bump as planned. Done
// tells which of its steps completed, also when VerBump returns an error.
type ModuleBump struct {
	// Dir is the directory of the module relative to the base directory of
	// the run, slash-separated. It is "." for the module at the base
	// directory.
	Dir string
	// Module is the directory of the module relative to the top level of
	// the repository, slash-separated. It is empty for the root module. It
	// prefixes the tags: sub/v1.2.0.
	Module string
	// Path is the module path its go.mod declares.
	Path string
	// Id is the textmod id tagging the version.
	Id string
	// File is the file holding the version, slash-separated and relative to
	// the top level of the repository.
	File string
	// Explicit tells that New is the ver of an entry of the input, not
	// computed by the target and release flags.
	Explicit bool
	// Current is the version the bump starts from, the greater of the
	// version in File and the highest tag, and New the version it sets.
	Current, New exver.Version
	// Tag is the tag of New. It is empty when New is a development version.
	Tag string
	// Next is the development version set after a final release, when
	// HasNext.
	Next    exver.Version
	HasNext bool
	// Pins are the requirements of go.mod moved to in-repo dependencies
	// before the release, dependencies first. One go get moves all of
	// them and one commit holds them.
	Pins []Pin
	// Commits are the messages of the release commits, in order. The pin
	// commits are not in it.
	Commits []string
	// Remote is the remote pushed to. Pushed lists the branch and the tag
	// to push, and is empty when the push is skipped.
	Remote string
	Pushed []string
	// Branch is the branch the commits are on. It is empty when the push is
	// skipped, and on a dry run from a detached HEAD.
	Branch string
	// GoSum tells that the module held a go.sum before the run.
	GoSum bool
	// NoCommit tells that only the version is rewritten.
	NoCommit bool
	// SkipPush tells that the push is skipped.
	SkipPush bool
	// Done lists the steps of Steps that completed, in order. A step that
	// failed is not in it, and no step after it ran.
	Done []Step
	// Commit is the full hash of HEAD after the last step completed. It is
	// empty until every step completed and on a dry run.
	Commit string
}

// Pin moves the requirement of a module on an in-repo dependency.
type Pin struct {
	// Dir is the directory of the dependency relative to the base directory
	// of the run, and Module the one relative to the top level of the
	// repository.
	Dir, Module string
	// Path is the module path of the dependency.
	Path string
	// Version is what go get receives after the @: the new version of the
	// dependency when its bump tags it, else the full hash of a commit. It
	// is empty while the commit is not made yet: a dry run leaves it empty
	// when the dependency's bump in the same run makes it.
	Version string
	// Unmarked tells that the dependency has no version mark. Its pin
	// follows the last commit touching the directory of the dependency.
	Unmarked bool
	// Stale tells that the dependency is not bumped in the run and the pin
	// follows its highest tag, which the module requires a lower version
	// than. A run requires the tag on the remote unless skip-push is set.
	Stale bool
}

// PinSubject returns the subject of the commit of the pins of b:
// "📦(<module>): pin <dep> at <version>", with one "<dep> at <version>" per
// pin, separated by commas.
func (b ModuleBump) PinSubject() string {
	scope := ""
	if b.Module != "" {
		scope = "(" + b.Module + ")"
	}

	pins := opiter.SlicesValues(b.Pins).
		Map(func(p Pin) string { return cmpOrDot(p.Module) + " at " + p.Version }).
		CollectSlice()

	return "📦" + scope + ": pin " + strings.Join(pins, ", ")
}

// PinArgs returns the arguments of the go get of the pins of b, one
// <path>@<version> per pin.
func (b ModuleBump) PinArgs() []string {
	return opiter.SlicesValues(b.Pins).
		Map(func(p Pin) string { return p.Path + "@" + p.Version }).
		CollectSlice()
}

// Step is one change VerBump makes to the repository for a module.
type Step string

const (
	// StepPinGet runs one go get moving the requirements of every pin.
	StepPinGet Step = "pin-get"
	// StepPinTidy runs go mod tidy after StepPinGet.
	StepPinTidy Step = "pin-tidy"
	// StepPinStage stages go.mod and go.sum.
	StepPinStage Step = "pin-stage"
	// StepPinCommit commits the pins.
	StepPinCommit Step = "pin-commit"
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

// pinSteps are the steps of the pins, in order.
//
// The pins share one go get and one go mod tidy. A go mod tidy between two
// go get runs sees the second dependency at its old version and fails when
// the module already imports a package only its new version has.
var pinSteps = []Step{StepPinGet, StepPinTidy, StepPinStage, StepPinCommit}

// Steps returns the changes b plans, in the order VerBump makes them.
func (b ModuleBump) Steps() []Step {
	if b.NoCommit {
		return []Step{StepRewrite}
	}

	var steps []Step

	if len(b.Pins) > 0 {
		steps = append(steps, pinSteps...)
	}

	steps = append(steps, StepRewrite, StepStage, StepCommit)

	if b.Tag != "" {
		steps = append(steps, StepTag)
	}

	if b.HasNext {
		steps = append(steps, StepRewriteNext, StepStageNext, StepCommitNext)
	}

	if !b.SkipPush {
		steps = append(steps, StepPush)
	}

	return steps
}

// releaseEnv is what the steps of a module need besides the module.
type releaseEnv struct {
	git   Git
	gocmd Go
	// top is the top level of the repository, where git runs.
	top string
	// moduleDir is the directory of the module, where textmod and go run.
	moduleDir string
	// hasGoSum reports whether the module holds a go.sum after go mod tidy.
	hasGoSum func() bool
}

// release makes the changes of b.Steps in order and returns b with Done
// listing those that completed and, when every step completed, Commit set
// to HEAD. It stops at the first failure and undoes nothing.
func release(ctx context.Context, env releaseEnv, b ModuleBump) (ModuleBump, error) {
	for _, step := range b.Steps() {
		if err := runStep(ctx, env, b, step); err != nil {
			return b, fmt.Errorf("%s: %s: %w", cmpOrDot(b.Module), step, err)
		}

		b.Done = append(b.Done, step)
	}

	if b.NoCommit {
		return b, nil
	}

	head, err := env.git(ctx, env.top, "rev-parse", "HEAD")
	if err != nil {
		return b, err
	}

	b.Commit = strings.TrimSpace(head)

	return b, nil
}

func runStep(ctx context.Context, env releaseEnv, b ModuleBump, step Step) error {
	var err error

	// go reads a go.work above the module and would resolve the dependency
	// to its directory in the work tree instead of the version pinned.
	goEnv := []string{"GOWORK=off"}

	switch step {
	case StepPinGet:
		_, err = env.gocmd(ctx, env.moduleDir, goEnv, append([]string{"get"}, b.PinArgs()...)...)
	case StepPinTidy:
		_, err = env.gocmd(ctx, env.moduleDir, goEnv, "mod", "tidy")
	case StepPinStage:
		files := []string{path.Join(b.Module, "go.mod")}
		if env.hasGoSum() {
			files = append(files, path.Join(b.Module, "go.sum"))
		}

		_, err = env.git(ctx, env.top, append([]string{"add", "--"}, files...)...)
	case StepPinCommit:
		_, err = env.git(ctx, env.top, "commit", "-m", b.PinSubject())
	case StepRewrite:
		err = writeVersion(ctx, env.moduleDir, b.Id, b.New)
	case StepRewriteNext:
		err = writeVersion(ctx, env.moduleDir, b.Id, b.Next)
	case StepStage, StepStageNext:
		_, err = env.git(ctx, env.top, "add", "--", b.File)
	case StepCommit:
		_, err = env.git(ctx, env.top, "commit", "-m", b.Commits[0])
	case StepCommitNext:
		_, err = env.git(ctx, env.top, "commit", "-m", b.Commits[1])
	case StepTag:
		_, err = env.git(ctx, env.top, "tag", "-a", "-m", b.Tag, "--", b.Tag)
	case StepPush:
		_, err = env.git(
			ctx,
			env.top,
			append([]string{"push", "--atomic", "--", b.Remote}, pushRefs(b)...)...)
	default:
		err = fmt.Errorf("unknown step %q", step)
	}

	return err
}

// pushRefs returns the refspecs of the atomic push: the branch and the tag
// when b has one.
func pushRefs(b ModuleBump) []string {
	refs := []string{b.Branch}
	if b.Tag != "" {
		refs = append(refs, "refs/tags/"+b.Tag)
	}

	return refs
}

// planRelease fills the tag, the next version and the commits of b, whose
// New is set. devel tells whether New is released untagged.
func planRelease(b ModuleBump, devel bool, develSuffix string) (ModuleBump, error) {
	if b.NoCommit {
		return b, nil
	}

	if !devel {
		b.Tag = withPrefix(b.Module, b.New)
	}

	if b.New.PreRelease() == "" {
		next, err := NextDevelVersion(b.New, develSuffix)
		if err != nil {
			return b, err
		}

		b.Next, b.HasNext = next, true
	}

	if devel {
		b.Commits = append(b.Commits, startMessage(b.Module, b.New))
	} else {
		b.Commits = append(b.Commits, releasePrefix(b.New)+b.Tag)
	}

	if b.HasNext {
		b.Commits = append(b.Commits, startMessage(b.Module, b.Next))
	}

	return b, nil
}

// validateConfig requires the settings that decide whether a version is a
// development version and what git is handed. An empty devel suffix would
// make every final release a development version.
func validateConfig(cfg VerConfig) error {
	var errs []error

	if cfg.Id == "" {
		errs = append(errs, errors.New("the id is empty; set --id or ver.id"))
	}

	if err := validateDevelSuffix(cfg.DevelSuffix); err != nil {
		errs = append(errs, fmt.Errorf("%w; set --devel-suffix or ver.devel_suffix", err))
	}

	switch {
	case cfg.Remote == "":
		errs = append(errs, errors.New("the remote is empty; set --remote or ver.remote"))
	case strings.HasPrefix(cfg.Remote, "-"):
		errs = append(errs, fmt.Errorf("the remote %q starts with a hyphen", cfg.Remote))
	}

	return errors.Join(errs...)
}

// targetChange returns the function computing the new version from the
// current one by target and release. It is nil with a nil error when
// neither is given.
func targetChange(
	target Target,
	release bool,
) (func(exver.Version) (exver.Version, error), error) {
	if target == TargetNone && !release {
		return nil, nil
	}

	if target == TargetRc && release {
		return nil, errors.New("--target rc excludes --release, which would drop the rc it sets")
	}

	return func(cur exver.Version) (exver.Version, error) {
		return BumpVersion(cur, target, release)
	}, nil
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

// checkClean requires a clean work tree.
func checkClean(ctx context.Context, git Git, top string) error {
	status, err := git(ctx, top, "status", "--porcelain")
	if err != nil {
		return err
	}

	if strings.TrimSpace(status) != "" {
		return errors.New("the work tree is dirty; commit or stash first")
	}

	return nil
}

// checkModule requires the tag of b, when it has one, to be absent. When b
// pushes, the tag must be absent on the remote too.
func checkModule(ctx context.Context, git Git, top string, b ModuleBump) error {
	if b.Tag != "" {
		ok, err := hasTag(ctx, git, top, b.Tag)
		if err != nil {
			return err
		}

		if ok {
			return fmt.Errorf("the tag %s exists already", b.Tag)
		}
	}

	if b.SkipPush || b.Tag == "" {
		return nil
	}

	ok, err := remoteHasTag(ctx, git, top, b.Remote, b.Tag)
	if err != nil {
		return err
	}

	if ok {
		return fmt.Errorf("the tag %s exists on %s already", b.Tag, b.Remote)
	}

	return nil
}

// checkUnfinished fails when HEAD or its parent is a release commit of the
// module whose run did not finish: its tag is missing, or, when b pushes,
// its tag is not on the remote. A run that stops after its release commit
// leaves the release commit there. Looking further back would mistake an
// old release the user chose not to push for an unfinished run.
func checkUnfinished(ctx context.Context, git Git, top string, b ModuleBump) error {
	out, err := git(ctx, top, "log", "-2", "--first-parent", "--format=%H %s")
	if err != nil {
		return err
	}

	for line := range strings.Lines(out) {
		hash, subject, _ := strings.Cut(strings.TrimSpace(line), " ")

		tag, ok := releaseTag(subject)
		if !ok || !isModuleTag(b.Module, tag) {
			continue
		}

		ok, err := hasTag(ctx, git, top, tag)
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

		if b.SkipPush {
			return nil
		}

		ok, err = remoteHasTag(ctx, git, top, b.Remote, tag)
		if err != nil {
			return err
		}

		if !ok {
			return fmt.Errorf(
				"the tag %s is not on %s; an earlier run stopped before its push. "+
					"Push it first with git push --atomic %s %s refs/tags/%s, "+
					"or undo it with git tag -d %s and git reset --hard %s^",
				tag, b.Remote, b.Remote, b.Branch, tag, tag, hash,
			)
		}

		return nil
	}

	return nil
}

// isModuleTag reports whether tag is a tag of the module: <module>/<version>,
// or <version> for the root module, with a full version.
func isModuleTag(module, tag string) bool {
	_, ok := moduleTagVersion(module, tag)
	return ok
}

// moduleTagVersion returns the version of tag when it is a tag of the
// module.
func moduleTagVersion(module, tag string) (exver.Version, bool) {
	v := tag

	if module != "" {
		var ok bool
		if v, ok = strings.CutPrefix(tag, module+"/"); !ok {
			return exver.Version{}, false
		}
	}

	ver, err := parseFullVersion(v)

	return ver, err == nil
}

func hasTag(ctx context.Context, git Git, top, tag string) (bool, error) {
	out, err := git(ctx, top, "tag", "--list", "--", tag)
	if err != nil {
		return false, err
	}

	return strings.TrimSpace(out) != "", nil
}

// remoteHasTag asks remote for refs/tags/<tag>. ls-remote matches its
// pattern against the tail of each ref, so the output is compared by the
// exact ref name.
func remoteHasTag(ctx context.Context, git Git, top, remote, tag string) (bool, error) {
	_, ok, err := remoteRef(ctx, git, top, remote, "refs/tags/"+tag)
	if err != nil {
		return false, fmt.Errorf("look up the tag %s on %s: %w", tag, remote, err)
	}

	return ok, nil
}

// remoteRef returns the object ref names on remote, matched by its exact
// name.
func remoteRef(ctx context.Context, git Git, top, remote, ref string) (string, bool, error) {
	out, err := git(ctx, top, "ls-remote", "--", remote, ref)
	if err != nil {
		return "", false, err
	}

	line, ok := opiter.StringsLines(out).
		Map(strings.TrimSpace).
		Filter(func(line string) bool { return strings.HasSuffix(line, "\t"+ref) }).
		First().
		Unpack()
	if !ok {
		return "", false, nil
	}

	hash, _, _ := strings.Cut(line, "\t")

	return hash, true, nil
}

func currentBranch(ctx context.Context, git Git, top string) (string, error) {
	out, err := git(ctx, top, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "", fmt.Errorf("find the branch to push: %w", err)
	}

	return strings.TrimSpace(out), nil
}

func withPrefix(module string, v exver.Version) string {
	if module == "" {
		return v.String()
	}

	return module + "/" + v.String()
}

// cmpOrDot names the root module, whose directory is empty, ".".
func cmpOrDot(module string) string {
	if module == "" {
		return "."
	}

	return module
}

// The prefixes start the subject of a release commit, followed by the tag.
const (
	finalPrefix        = "🔖: release "
	candidatePrefix    = "🔖: release candidate "
	experimentalPrefix = "🔖: experimental "
)

// The start subject is startPrefix, the tag of the development version and
// startSuffix.
const (
	startPrefix = "👷: start "
	startSuffix = " development cycle"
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
	return startPrefix + withPrefix(module, v) + startSuffix
}
