package kama

import (
	"testing"

	"github.com/ngicks/go-common/exver"
	"gotest.tools/v3/assert"
)

func TestBumpVersion(t *testing.T) {
	cases := []struct {
		cur     string
		target  Target
		release bool
		want    string
		err     string
	}{
		{cur: "v0.2.1-devel", release: true, want: "v0.2.1"},
		{cur: "v0.2.1-devel+build.1", release: true, want: "v0.2.1"},
		{cur: "v0.2.1-devel", target: TargetPatch, want: "v0.2.2-devel"},
		{cur: "v0.2.1-devel", target: TargetMinor, want: "v0.3.0-devel"},
		{cur: "v0.2.1-devel", target: TargetMinor, release: true, want: "v0.3.0"},
		{cur: "v0.2.1-devel", target: TargetMajor, release: true, want: "v1.0.0"},
		{cur: "v1.2.3", target: TargetPatch, want: "v1.2.4"},
		{cur: "v1.2.3.4", target: TargetMinor, want: "v1.3.0.0"},
		{cur: "v1.2.3.4", target: TargetExtra, want: "v1.2.3.5"},
		{cur: "v1.2.3", target: TargetExtra, want: "v1.2.3.1"},
		{cur: "1.2.3", target: TargetMajor, want: "2.0.0"},
		{cur: "v1.2", target: TargetPatch, want: "v1.2.1"},
		{cur: "v1.0.0-rc.1", target: TargetPreRelease, want: "v1.0.0-rc.2"},
		{cur: "v1.0.0-devel.9", target: TargetPreRelease, want: "v1.0.0-devel.10"},
		{cur: "v1.0.0-9", target: TargetPreRelease, want: "v1.0.0-10"},
		{cur: "v1.0.0-rc.1", target: TargetPreRelease, release: true, want: "v1.0.0"},
		{cur: "v1.0.0-rc.1+b", target: TargetPreRelease, want: "v1.0.0-rc.2+b"},
		{cur: "v1.0.0-rc", target: TargetPreRelease, want: "v1.0.0-rc.1"},
		{cur: "v1.0.0-devel", target: TargetRc, want: "v1.0.0-rc.1"},
		{cur: "v1.0.0-devel.3", target: TargetRc, want: "v1.0.0-rc.1"},
		{cur: "v1.0.0-rc", target: TargetRc, want: "v1.0.0-rc.1"},
		{cur: "v1.0.0-rc.1", target: TargetRc, want: "v1.0.0-rc.2"},
		{cur: "v1.0.0-rc.9+b", target: TargetRc, want: "v1.0.0-rc.10+b"},
		{cur: "v1.2.3.4-alpha", target: TargetRc, want: "v1.2.3.4-rc.1"},
		{cur: "v1.0.0", target: TargetRc, err: "no pre-release"},
		{cur: "v1.0.0-rc.x", target: TargetRc, err: "no number to increment"},
		{cur: "v1.0.0-beta", target: TargetPreRelease, want: "v1.0.0-beta.1"},
		{cur: "v1.0.0-devel", target: TargetPreRelease, want: "v1.0.0-devel.1"},
		{cur: "v1.0.0-alpha.x", target: TargetPreRelease, want: "v1.0.0-alpha.x.1"},
		{cur: "v1.0.0-rc+b", target: TargetPreRelease, want: "v1.0.0-rc.1+b"},
		{cur: "v1.0.0", target: TargetNone, want: "v1.0.0"},
		{cur: "v1.0.0", target: TargetPreRelease, err: "has no pre-release to bump"},
		{cur: "v1.0.9999", target: TargetPatch, err: "too large"},
		{cur: "v1.0.0", target: "nope", err: "unknown target"},
	}

	for _, c := range cases {
		got, err := BumpVersion(exver.MustParse(c.cur), c.target, c.release)
		if c.err != "" {
			assert.ErrorContains(t, err, c.err, "%s %s", c.cur, c.target)
			continue
		}

		assert.NilError(t, err, "%s %s", c.cur, c.target)
		assert.Equal(t, got.String(), c.want, "%s %s %v", c.cur, c.target, c.release)
	}
}

func TestParseTarget(t *testing.T) {
	for _, s := range []string{"", "major", "minor", "patch", "extra", "prerelease", "rc"} {
		got, err := ParseTarget(s)
		assert.NilError(t, err)
		assert.Equal(t, string(got), s)
	}

	_, err := ParseTarget("micro")
	assert.ErrorContains(t, err, `unknown target "micro"`)
}

func TestIsDevelVersion(t *testing.T) {
	cases := []struct {
		v    string
		want bool
	}{
		{"v0.1.0-devel", true},
		{"v0.1.0-devel.20240101", true},
		{"v0.1.0", false},
		{"v0.1.0-rc.1", false},
		{"v0.1.0-develop", false},
		{"v0.1.0-alpha.devel", false},
	}

	for _, c := range cases {
		assert.Equal(t, IsDevelVersion(exver.MustParse(c.v), "devel"), c.want, c.v)
	}

	// exver accepts an empty pre-release, so a final release would match
	// the empty suffix without the guard.
	assert.Assert(t, !IsDevelVersion(exver.MustParse("v0.1.0"), ""))
	assert.Assert(t, !IsDevelVersion(exver.MustParse("v0.1.0-devel"), ""))
}

func TestValidateDevelSuffix(t *testing.T) {
	for _, s := range []string{"devel", "dev.1", "pre-release", "0", "x.0a"} {
		assert.NilError(t, validateDevelSuffix(s), s)
	}

	cases := []struct{ suffix, err string }{
		{"", "the devel suffix is empty"},
		{"devel.", "empty identifier"},
		{".devel", "empty identifier"},
		{"de..vel", "empty identifier"},
		{"de vel", `the devel suffix "de vel"`},
		{"devel+meta", `the devel suffix "devel+meta"`},
	}

	for _, c := range cases {
		assert.ErrorContains(t, validateDevelSuffix(c.suffix), c.err, c.suffix)
	}
}

func TestNextDevelVersion(t *testing.T) {
	cases := []struct{ v, suffix, want string }{
		{"v0.2.0", "devel", "v0.2.1-devel"},
		{"v0.2.0+meta", "devel", "v0.2.1-devel"},
		{"1.2.3", "dev", "1.2.4-dev"},
		{"v1.2.3.1", "devel", "v1.2.4.0-devel"},
	}

	for _, c := range cases {
		got, err := NextDevelVersion(exver.MustParse(c.v), c.suffix)
		assert.NilError(t, err)
		assert.Equal(t, got.String(), c.want)
	}
}
