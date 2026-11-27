package kama

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ngicks/go-common/exver"
)

// Target names the component of a version that bump-libver increments.
type Target string

const (
	TargetNone       Target = ""
	TargetMajor      Target = "major"
	TargetMinor      Target = "minor"
	TargetPatch      Target = "patch"
	TargetExtra      Target = "extra"
	TargetPreRelease Target = "prerelease"
)

// Targets lists every target in the order of the components.
func Targets() []Target {
	return []Target{TargetMajor, TargetMinor, TargetPatch, TargetExtra, TargetPreRelease}
}

// ParseTarget returns the target s names. The empty string is TargetNone.
func ParseTarget(s string) (Target, error) {
	t := Target(s)
	if t == TargetNone || slices.Contains(Targets(), t) {
		return t, nil
	}

	return TargetNone, fmt.Errorf(
		"unknown target %q; want one of major, minor, patch, extra, prerelease",
		s,
	)
}

// BumpVersion returns cur with target bumped, then with the pre-release and
// the build metadata dropped when release is true.
//
// major, minor, patch and extra increment that component and reset every
// lower component cur has to 0. A component cur lacks is added as exver adds
// it: extra on v1.2.3 gives v1.2.3.1. They keep the pre-release and the
// build metadata. prerelease increments the last dot-separated identifier of
// the pre-release when it is a non-negative integer, and appends .1
// otherwise: rc.1 gives rc.2, and rc gives rc.1. A version without a
// pre-release is an error.
// TargetNone changes nothing.
func BumpVersion(cur exver.Version, target Target, release bool) (exver.Version, error) {
	next, err := bumpTarget(cur, target)
	if err != nil {
		return exver.Version{}, err
	}

	if release {
		next = next.DropPreRelease().DropBuild()
	}

	return next, nil
}

func bumpTarget(cur exver.Version, target Target) (exver.Version, error) {
	if target == TargetPreRelease {
		pre, err := bumpPreRelease(cur.PreRelease())
		if err != nil {
			return exver.Version{}, fmt.Errorf("bump prerelease of %s: %w", cur, err)
		}

		return cur.WithPreRelease(pre)
	}

	if target == TargetNone {
		return cur, nil
	}

	idx := slices.Index(Targets(), target)
	if idx < 0 || target == TargetPreRelease {
		return exver.Version{}, fmt.Errorf("unknown target %q", target)
	}

	core := cur.Core()

	core, err := setComponent(core, idx, core.Component()[idx]+1)
	if err != nil {
		return exver.Version{}, fmt.Errorf("bump %s of %s: %w", target, cur, err)
	}

	for i := idx + 1; i < core.Len(); i++ {
		if core, err = setComponent(core, i, 0); err != nil {
			return exver.Version{}, err
		}
	}

	return cur.WithCore(core), nil
}

func setComponent(c exver.Core, idx int, n uint16) (exver.Core, error) {
	switch idx {
	case 0:
		return c.WithMajor(n)
	case 1:
		return c.WithMinor(n)
	case 2:
		return c.WithPatch(n)
	default:
		return c.WithExtra(n)
	}
}

func bumpPreRelease(pre string) (string, error) {
	if pre == "" {
		return "", errors.New("the version has no pre-release to bump; give --set to add one")
	}

	i := strings.LastIndexByte(pre, '.')
	head, last := pre[:i+1], pre[i+1:]

	n, err := strconv.ParseUint(last, 10, 64)
	if err != nil {
		return pre + ".1", nil
	}

	return head + strconv.FormatUint(n+1, 10), nil
}

// IsDevelVersion reports whether v is a development version: its
// pre-release is suffix or starts with suffix followed by a dot. No version
// is a development version of the empty suffix.
func IsDevelVersion(v exver.Version, suffix string) bool {
	pre := v.PreRelease()
	return suffix != "" && (pre == suffix || strings.HasPrefix(pre, suffix+"."))
}

// validateDevelSuffix requires suffix to be a pre-release exver accepts,
// with no empty identifier.
func validateDevelSuffix(suffix string) error {
	if suffix == "" {
		return errors.New("the devel suffix is empty")
	}

	// WithPreRelease accepts a trailing dot, which leaves an empty identifier.
	if slices.Contains(strings.Split(suffix, "."), "") {
		return fmt.Errorf("the devel suffix %q has an empty identifier", suffix)
	}

	if _, err := (exver.Version{}).WithPreRelease(suffix); err != nil {
		return fmt.Errorf("the devel suffix %q: %w", suffix, err)
	}

	return nil
}

// NextDevelVersion returns the development version after the release v:
// its patch incremented, with suffix as the pre-release and no build
// metadata.
func NextDevelVersion(v exver.Version, suffix string) (exver.Version, error) {
	next, err := BumpVersion(v.DropPreRelease().DropBuild(), TargetPatch, false)
	if err != nil {
		return exver.Version{}, err
	}

	return next.WithPreRelease(suffix)
}
