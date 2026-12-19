package kama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/opiter"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/textmod"
)

// testGit runs git apart from the configuration of the user and from the
// repository a caller may run in: it drops every GIT_ variable, such as the
// GIT_DIR a git hook exports, and sets no global or system config, a fixed
// identity and no signing.
func testGit() Git {
	env := opiter.SlicesValues(os.Environ()).
		Filter(func(kv string) bool { return !strings.HasPrefix(kv, "GIT_") }).
		CollectSlice()

	env = append(env,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=kama test",
		"GIT_AUTHOR_EMAIL=kama@example.invalid",
		"GIT_COMMITTER_NAME=kama test",
		"GIT_COMMITTER_EMAIL=kama@example.invalid",
		"GIT_TERMINAL_PROMPT=0",
	)

	return func(ctx context.Context, dir string, args ...string) (string, error) {
		args = append([]string{
			"-c", "commit.gpgsign=false",
			"-c", "tag.gpgsign=false",
			"-c", "init.defaultBranch=main",
		}, args...)

		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = env

		out, err := cmd.Output()
		if err != nil {
			var stderr []byte
			if ee, ok := errors.AsType[*exec.ExitError](err); ok {
				stderr = ee.Stderr
			}

			return string(out), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, stderr)
		}

		return string(out), nil
	}
}

func libverSrc(version string) string {
	return "package libver\n\n" +
		"//kama:textmod libver, format=\"ver\"\n" +
		"const Version = \"" + version + "\"\n"
}

// testRepo is a work tree on the branch main with a local bare repository
// as its remote origin.
type testRepo struct {
	t      *testing.T
	dir    string
	remote string
}

func newTestRepo(t *testing.T, files map[string]string) testRepo {
	t.Helper()

	base := t.TempDir()
	r := testRepo{t: t, dir: filepath.Join(base, "work"), remote: filepath.Join(base, "remote.git")}

	for name, content := range files {
		p := filepath.Join(r.dir, filepath.FromSlash(name))
		assert.NilError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		assert.NilError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	r.git(base, "init", "-q", "--bare", r.remote)
	r.git(r.dir, "init", "-q")
	r.git(r.dir, "add", ".")
	r.git(r.dir, "commit", "-q", "-m", "init")
	r.git(r.dir, "remote", "add", "origin", r.remote)

	return r
}

// defaultRepo holds the root module at v0.1.0-devel and the module sub at
// v1.0.0-rc.1.
func defaultRepo(t *testing.T) testRepo {
	t.Helper()

	return newTestRepo(t, map[string]string{
		"go.mod":                     "module github.com/t/m\n\ngo 1.22\n",
		"internal/libver/libver.go":  libverSrc("v0.1.0-devel"),
		"sub/go.mod":                 "module github.com/t/m/sub\n\ngo 1.22\n",
		"sub/internal/libver/doc.go": "package libver\n",
		"sub/internal/libver/v.go":   libverSrc("v1.0.0-rc.1"),
	})
}

func (r testRepo) git(dir string, args ...string) string {
	r.t.Helper()

	out, err := testGit()(r.t.Context(), dir, args...)
	assert.NilError(r.t, err)

	return strings.TrimSpace(out)
}

func (r testRepo) log() []string {
	return strings.Split(r.git(r.dir, "log", "--format=%s"), "\n")
}

func (r testRepo) remoteRefs() string {
	return r.git(r.remote, "for-each-ref", "--format=%(refname)")
}

func (r testRepo) version(file string) string {
	r.t.Helper()

	b, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(file)))
	assert.NilError(r.t, err)

	_, v, _ := strings.Cut(string(b), "const Version = ")

	return strings.Trim(strings.TrimSpace(v), `"`)
}

func (r testRepo) bumpAll(opt VerBumpOption) (VerBumpResult, error) {
	if opt.Dir == "" {
		opt.Dir = r.dir
	}

	if opt.Git == nil {
		opt.Git = testGit()
	}

	if opt.Go == nil {
		opt.Go = fakeGo(r.t, nil)
	}

	if opt.Config.Id == "" {
		opt.Config = DefaultConfig().Ver
	}

	return VerBump(r.t.Context(), opt)
}

// bump bumps the module at module, "." for the root module, alone and
// returns its bump.
func (r testRepo) bump(module string, opt VerBumpOption) (ModuleBump, error) {
	opt.Modules = []string{module}

	res, err := r.bumpAll(opt)
	if len(res.Modules) == 0 {
		return ModuleBump{}, err
	}

	return res.Modules[0], err
}

// skipPush is the default config with skip-push set.
func skipPush() VerConfig {
	cfg := DefaultConfig().Ver
	cfg.SkipPush = true

	return cfg
}

func TestVerBumpReleaseFromDevel(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Release: true})
	assert.NilError(t, err)

	assert.Equal(t, res.File, "internal/libver/libver.go")
	assert.Equal(t, res.Current.String(), "v0.1.0-devel")
	assert.Equal(t, res.New.String(), "v0.1.0")
	assert.Equal(t, res.Tag, "v0.1.0")
	assert.Assert(t, res.HasNext)
	assert.Equal(t, res.Next.String(), "v0.1.1-devel")
	assert.DeepEqual(t, res.Pushed, []string{"main", "v0.1.0"})

	assert.DeepEqual(t, r.log(), []string{
		"👷: start v0.1.1-devel development cycle",
		"🔖: release v0.1.0",
		"init",
	})
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.1-devel")
	assert.Equal(
		t,
		r.git(r.dir, "show", "v0.1.0:internal/libver/libver.go"),
		strings.TrimSpace(libverSrc("v0.1.0")),
	)
	assert.Equal(t, r.git(r.dir, "cat-file", "-t", "v0.1.0"), "tag")
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/v0.1.0")
	assert.Equal(t, r.git(r.remote, "rev-parse", "main"), r.git(r.dir, "rev-parse", "HEAD"))
	assert.Equal(t, r.git(r.dir, "status", "--porcelain"), "")
}

func TestVerBumpMinorRelease(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Target: TargetMinor, Release: true, Config: skipPush()})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.2.0")
	assert.Equal(t, res.Next.String(), "v0.2.1-devel")
	assert.DeepEqual(t, r.log(), []string{
		"👷: start v0.2.1-devel development cycle",
		"🔖: release v0.2.0",
		"init",
	})

	// skip-push keeps the commits and the tag local.
	assert.Equal(t, len(res.Pushed), 0)
	assert.Equal(t, r.remoteRefs(), "")
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "v0.2.0")
}

func TestVerBumpPreReleaseOfSubmodule(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump("sub/", VerBumpOption{Target: TargetPreRelease})
	assert.NilError(t, err)
	assert.Equal(t, res.File, "sub/internal/libver/v.go")
	assert.Equal(t, res.New.String(), "v1.0.0-rc.2")
	assert.Equal(t, res.Tag, "sub/v1.0.0-rc.2")
	assert.Assert(t, !res.HasNext)
	assert.DeepEqual(t, r.log(), []string{"🔖: release candidate sub/v1.0.0-rc.2", "init"})
	assert.Equal(t, r.version("sub/internal/libver/v.go"), "v1.0.0-rc.2")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/sub/v1.0.0-rc.2")
}

func TestVerBumpDevelBump(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Target: TargetMinor})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.2.0-devel")
	assert.Equal(t, res.Tag, "")
	assert.Assert(t, !res.HasNext)
	assert.DeepEqual(t, r.log(), []string{"👷: start v0.2.0-devel development cycle", "init"})
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "")
	assert.Equal(t, r.remoteRefs(), "refs/heads/main")
}

func TestVerBumpPreReleaseOfDevel(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Target: TargetPreRelease})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0-devel.1")
	assert.Equal(t, res.Tag, "v0.1.0-devel.1")
	assert.Assert(t, !res.HasNext)
	assert.DeepEqual(t, r.log(), []string{"🔖: experimental v0.1.0-devel.1", "init"})
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel.1")
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/v0.1.0-devel.1")

	res, err = r.bump(".", VerBumpOption{Target: TargetPreRelease})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0-devel.2")
	assert.Equal(t, res.Tag, "v0.1.0-devel.2")
	assert.DeepEqual(
		t,
		r.log(),
		[]string{"🔖: experimental v0.1.0-devel.2", "🔖: experimental v0.1.0-devel.1", "init"},
	)
	assert.Equal(
		t,
		r.remoteRefs(),
		"refs/heads/main\nrefs/tags/v0.1.0-devel.1\nrefs/tags/v0.1.0-devel.2",
	)

	// --release on the tagged test version gives the final release.
	res, err = r.bump(".", VerBumpOption{Release: true})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0")
	assert.Equal(t, res.Tag, "v0.1.0")
	assert.Equal(t, res.Next.String(), "v0.1.1-devel")
}

// TestVerBumpRc cuts the first release candidate from a development
// version, the next one from it, and the final release from that.
func TestVerBumpRc(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Target: TargetRc})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0-rc.1")
	assert.Equal(t, res.Tag, "v0.1.0-rc.1")
	assert.Assert(t, !res.HasNext)
	assert.DeepEqual(t, r.log(), []string{"🔖: release candidate v0.1.0-rc.1", "init"})
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-rc.1")
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/v0.1.0-rc.1")

	res, err = r.bump(".", VerBumpOption{Target: TargetRc})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "v0.1.0-rc.2")
	assert.Equal(
		t,
		r.remoteRefs(),
		"refs/heads/main\nrefs/tags/v0.1.0-rc.1\nrefs/tags/v0.1.0-rc.2",
	)

	res, err = r.bump(".", VerBumpOption{Release: true})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "v0.1.0")
	assert.Equal(t, res.Next.String(), "v0.1.1-devel")
}

// TestVerBumpRcAfterExperimental cuts the first release candidate from
// a tagged experimental version of a submodule.
func TestVerBumpRcAfterExperimental(t *testing.T) {
	r := newTestRepo(t, map[string]string{
		"go.mod":                        "module github.com/t/m\n\ngo 1.22\n",
		"sub/go.mod":                    "module github.com/t/m/sub\n\ngo 1.22\n",
		"sub/internal/libver/libver.go": libverSrc("v0.2.0-devel.1"),
	})

	res, err := r.bump("sub", VerBumpOption{Target: TargetRc})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "sub/v0.2.0-rc.1")
	assert.DeepEqual(t, r.log(), []string{"🔖: release candidate sub/v0.2.0-rc.1", "init"})
}

// TestVerBumpRcOfRcSuffix tags the release candidate although the devel
// suffix makes it a development version.
func TestVerBumpRcOfRcSuffix(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bump(".", VerBumpOption{Target: TargetRc, Config: VerConfig{
		Id: "libver", DevelSuffix: "rc", Remote: "origin", SkipPush: true,
	}})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "v0.1.0-rc.1")
}

// An input version is tagged unless its pre-release is exactly the devel
// suffix.
func TestVerBumpInputDevel(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bumpAll(VerBumpOption{Input: `{".": {"ver": "v0.2.0-devel"}}`})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 1)
	assert.Equal(t, res.Modules[0].Tag, "")
	assert.DeepEqual(t, r.log(), []string{"👷: start v0.2.0-devel development cycle", "init"})
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "")

	res, err = r.bumpAll(VerBumpOption{Input: `{".": {"ver": "v0.2.0-devel.1"}}`})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].Tag, "v0.2.0-devel.1")
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "v0.2.0-devel.1")
}

func TestVerBumpNoCommit(t *testing.T) {
	r := defaultRepo(t)

	// --no-commit needs no clean work tree.
	assert.NilError(t, os.WriteFile(filepath.Join(r.dir, "dirty"), nil, 0o644))

	res, err := r.bump(".", VerBumpOption{Release: true, NoCommit: true})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0")
	assert.DeepEqual(t, r.log(), []string{"init"})
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "")
	assert.Equal(t, r.remoteRefs(), "")
}

func TestVerBumpDryRun(t *testing.T) {
	r := defaultRepo(t)

	// A dry run previews from a dirty work tree too.
	assert.NilError(t, os.WriteFile(filepath.Join(r.dir, "dirty"), nil, 0o644))

	res, err := r.bump(".", VerBumpOption{Release: true, DryRun: true})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "v0.1.0")
	assert.Equal(t, res.Next.String(), "v0.1.1-devel")
	assert.DeepEqual(t, res.Commits, []string{
		"🔖: release v0.1.0",
		"👷: start v0.1.1-devel development cycle",
	})
	assert.DeepEqual(t, res.Pushed, []string{"main", "v0.1.0"})

	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
	assert.DeepEqual(t, r.log(), []string{"init"})
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "")
}

func TestVerBumpInputRelease(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bumpAll(VerBumpOption{Input: `{".": {"ver": "v3.0.0"}}`})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].Tag, "v3.0.0")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v3.0.1-devel")

	// A rerun with the same input skips the module: its mark holds the next
	// development version, and its highest tag is the version asked for.
	res, err = r.bumpAll(VerBumpOption{Input: `{".": {"ver": "v3.0.0"}}`})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 0)
	assert.DeepEqual(t, res.Skipped, []VerSkip{{Dir: ".", Version: "v3.0.0"}})
}

func TestVerBumpExistingTag(t *testing.T) {
	r := defaultRepo(t)
	r.git(r.dir, "tag", "v0.1.0")

	_, err := r.bump(".", VerBumpOption{Release: true})
	assert.ErrorContains(t, err, "the tag v0.1.0 exists already")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
	assert.DeepEqual(t, r.log(), []string{"init"})
}

func TestVerBumpDirtyTree(t *testing.T) {
	r := defaultRepo(t)
	assert.NilError(t, os.WriteFile(filepath.Join(r.dir, "dirty"), nil, 0o644))

	_, err := r.bump(".", VerBumpOption{Release: true})
	assert.ErrorContains(t, err, "the work tree is dirty")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
}

// TestVerBumpFromSubdirectory runs from the directory of sub. The tag is
// prefixed with the directory relative to the top level all the same.
func TestVerBumpFromSubdirectory(t *testing.T) {
	r := defaultRepo(t)

	res, err := r.bumpAll(VerBumpOption{
		Dir:     filepath.Join(r.dir, "sub"),
		Target:  TargetRc,
		Modules: []string{"."},
	})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].Dir, ".")
	assert.Equal(t, res.Modules[0].Tag, "sub/v1.0.0-rc.2")
	assert.Equal(t, res.Modules[0].File, "sub/internal/libver/v.go")
	assert.Equal(t, r.version("sub/internal/libver/v.go"), "v1.0.0-rc.2")
}

// TestVerBumpRawString releases a version spelled as a raw string,
// which textmod keeps raw.
func TestVerBumpRawString(t *testing.T) {
	r := newTestRepo(t, map[string]string{
		"go.mod": "module github.com/t/m\n\ngo 1.22\n",
		"internal/libver/libver.go": strings.ReplaceAll(libverSrc("v0.1.0-devel"), `"v0.1.0-devel"`,
			"`v0.1.0-devel`"),
	})

	res, err := r.bump(".", VerBumpOption{Release: true, Config: skipPush()})
	assert.NilError(t, err)
	assert.Equal(t, res.New.String(), "v0.1.0")
	assert.Equal(t, r.version("internal/libver/libver.go"), "`v0.1.1-devel`")
}

func TestVerBumpDuplicateId(t *testing.T) {
	r := newTestRepo(t, map[string]string{
		"go.mod":      "module github.com/t/m\n\ngo 1.22\n",
		"a/libver.go": strings.Replace(libverSrc("v0.1.0-devel"), "libver\n", "a\n", 1),
		"b/libver.go": strings.Replace(libverSrc("v9.0.0-devel"), "libver\n", "b\n", 1),
	})

	res, err := r.bumpAll(VerBumpOption{Modules: []string{"."}, Release: true, Config: skipPush()})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].File, "a/libver.go")
	assert.Equal(t, len(res.Warnings), 1)
	assert.Assert(t, errors.Is(res.Warnings[0], textmod.ErrDuplicateId))
	assert.Equal(t, r.version("b/libver.go"), "v9.0.0-devel")
}

// TestVerBumpInvalidConfig calls VerBump directly: r.bump replaces a
// config with an empty id by the defaults.
func TestVerBumpInvalidConfig(t *testing.T) {
	cases := []struct {
		name   string
		module string
		cfg    func(c *VerConfig)
		err    string
	}{
		{
			name: "empty devel suffix",
			cfg:  func(c *VerConfig) { c.DevelSuffix = "" },
			err:  "the devel suffix is empty",
		},
		{
			name: "bad devel suffix",
			cfg:  func(c *VerConfig) { c.DevelSuffix = "a..b" },
			err:  "empty identifier",
		},
		{name: "empty id", cfg: func(c *VerConfig) { c.Id = "" }, err: "the id is empty"},
		{
			name: "empty remote",
			cfg:  func(c *VerConfig) { c.Remote = "" },
			err:  "the remote is empty",
		},
		{
			name: "option remote",
			cfg:  func(c *VerConfig) { c.Remote = "--mirror" },
			err:  "starts with a hyphen",
		},
		{
			name:   "option module",
			module: "-sub",
			cfg:    func(*VerConfig) {},
			err:    "starts with a hyphen",
		},
	}

	r := defaultRepo(t)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := DefaultConfig().Ver
			c.cfg(&cfg)

			_, err := VerBump(t.Context(), VerBumpOption{
				Dir:     r.dir,
				Modules: []string{cmp.Or(c.module, ".")},
				Release: true,
				Config:  cfg,
				Git:     testGit(),
			})
			assert.ErrorContains(t, err, c.err)
			assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
			assert.DeepEqual(t, r.log(), []string{"init"})
			assert.Equal(t, r.git(r.dir, "tag", "--list"), "")
		})
	}
}

func TestVerBumpErrors(t *testing.T) {
	cases := []struct {
		name string
		opt  VerBumpOption
		err  string
	}{
		{
			name: "nothing to do",
			opt:  VerBumpOption{Modules: []string{"."}},
			err:  "give --target or --release",
		},
		{
			name: "input without ver nor target",
			opt:  VerBumpOption{Input: `{".": {}}`},
			err:  "asks to bump . by --target or --release; give one",
		},
		{
			name: "bad input ver",
			opt:  VerBumpOption{Input: `{".": {"ver": "nope"}}`},
			err:  "ver nope",
		},
		{
			name: "short input ver",
			opt:  VerBumpOption{Input: `{".": {"ver": "v1.2"}}`},
			err:  "want major, minor and patch",
		},
		{
			name: "input key naming no module",
			opt:  VerBumpOption{Input: `{"nope": {"ver": "v1.0.0"}}`},
			err:  "module directory nope",
		},
		{
			name: "input key leaving the base",
			opt:  VerBumpOption{Input: `{"../x": {"ver": "v1.0.0"}}`},
			err:  "leaves",
		},
		{
			name: "malformed input",
			opt:  VerBumpOption{Input: `{".": `},
			err:  "parse the version document",
		},
		{
			name: "input file leaving the base",
			opt:  VerBumpOption{Input: "../x.json"},
			err:  "read --input ../x.json",
		},
		{
			name: "input with modules",
			opt:  VerBumpOption{Input: `{}`, Modules: []string{"."}},
			err:  "--input excludes module directories",
		},
		{
			name: "rc with release",
			opt:  VerBumpOption{Modules: []string{"."}, Target: TargetRc, Release: true},
			err:  "--target rc excludes --release",
		},
		{
			name: "escaping module",
			opt:  VerBumpOption{Modules: []string{"../x"}, Release: true},
			err:  "leaves",
		},
		{
			name: "directory without go.mod",
			opt:  VerBumpOption{Modules: []string{"internal"}, Release: true},
			err:  "module directory internal",
		},
	}

	r := defaultRepo(t)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := r.bumpAll(c.opt)
			assert.ErrorContains(t, err, c.err)
			assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
			assert.DeepEqual(t, r.log(), []string{"init"})
		})
	}
}

// TestVerBumpUnknownId skips the module whose packages carry no mark of the
// id, with a warning.
func TestVerBumpUnknownId(t *testing.T) {
	r := defaultRepo(t)

	cfg := DefaultConfig().Ver
	cfg.Id = "nope"

	res, err := r.bumpAll(VerBumpOption{Modules: []string{"."}, Release: true, Config: cfg})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 0)
	assert.Equal(t, len(res.Warnings), 1)
	assert.ErrorContains(t, res.Warnings[0], ". has no version mark; skipped")
	assert.DeepEqual(t, r.log(), []string{"init"})
}

// failingGit runs testGit and records the arguments of every call in calls.
// It fails the nth call, counted from 1, whose first argument is sub,
// without running it.
func failingGit(calls *[][]string, sub string, nth int) Git {
	git := testGit()
	seen := 0

	return func(ctx context.Context, dir string, args ...string) (string, error) {
		*calls = append(*calls, args)

		if len(args) > 0 && args[0] == sub {
			seen++
			if seen == nth {
				return "", fmt.Errorf("git %s: injected failure", sub)
			}
		}

		return git(ctx, dir, args...)
	}
}

func TestVerBumpStepFails(t *testing.T) {
	cases := []struct {
		sub  string
		nth  int
		done []Step
		// log is the commit subjects after the failure, newest first.
		log     []string
		version string
		staged  bool
		tagged  bool
	}{
		{
			sub: "add", nth: 1,
			done:    []Step{StepRewrite},
			log:     []string{"init"},
			version: "v0.1.0",
		},
		{
			sub: "commit", nth: 1,
			done:    []Step{StepRewrite, StepStage},
			log:     []string{"init"},
			version: "v0.1.0",
			staged:  true,
		},
		{
			// The first tag call lists the tags of the module, the second
			// checks the tag.
			sub: "tag", nth: 3,
			done:    []Step{StepRewrite, StepStage, StepCommit},
			log:     []string{"🔖: release v0.1.0", "init"},
			version: "v0.1.0",
		},
		{
			sub: "commit",
			nth: 2,
			done: []Step{
				StepRewrite,
				StepStage,
				StepCommit,
				StepTag,
				StepRewriteNext,
				StepStageNext,
			},
			log:     []string{"🔖: release v0.1.0", "init"},
			version: "v0.1.1-devel",
			staged:  true,
			tagged:  true,
		},
		{
			sub: "push", nth: 1,
			done: []Step{
				StepRewrite, StepStage, StepCommit, StepTag,
				StepRewriteNext, StepStageNext, StepCommitNext,
			},
			log: []string{
				"👷: start v0.1.1-devel development cycle",
				"🔖: release v0.1.0",
				"init",
			},
			version: "v0.1.1-devel",
			tagged:  true,
		},
	}

	for _, c := range cases {
		t.Run(fmt.Sprintf("%s#%d", c.sub, c.nth), func(t *testing.T) {
			r := defaultRepo(t)

			var calls [][]string

			res, err := r.bump(
				".",
				VerBumpOption{Release: true, Git: failingGit(&calls, c.sub, c.nth)},
			)
			assert.ErrorContains(t, err, "injected failure")
			assert.DeepEqual(t, res.Done, c.done)

			// Nothing runs after the failing call.
			last := calls[len(calls)-1]
			assert.Equal(t, last[0], c.sub)

			assert.DeepEqual(t, r.log(), c.log)
			assert.Equal(t, r.version("internal/libver/libver.go"), c.version)
			assert.Equal(t, r.git(r.dir, "diff", "--cached", "--name-only") != "", c.staged)
			assert.Equal(t, r.git(r.dir, "tag", "--list") == "v0.1.0", c.tagged)
			assert.Equal(t, r.remoteRefs(), "")
		})
	}
}

func TestVerBumpAtomicPush(t *testing.T) {
	r := defaultRepo(t)

	var calls [][]string

	_, err := r.bump(".", VerBumpOption{Release: true, Git: failingGit(&calls, "none", 1)})
	assert.NilError(t, err)

	pushes := opiter.SlicesValues(calls).
		Filter(func(args []string) bool { return args[0] == "push" }).
		CollectSlice()
	assert.DeepEqual(
		t,
		pushes,
		[][]string{{"push", "--atomic", "--", "origin", "main", "refs/tags/v0.1.0"}},
	)
}

func TestReleasePrefix(t *testing.T) {
	for version, prefix := range map[string]string{
		"v1.0.0":         "🔖: release ",
		"v1.0.0-rc":      "🔖: release candidate ",
		"v1.0.0-rc.1":    "🔖: release candidate ",
		"v1.0.0-rc2":     "🔖: release candidate ",
		"v1.0.0-rc2.1":   "🔖: release candidate ",
		"v1.0.0-rcx.1":   "🔖: experimental ",
		"v1.0.0-pre.rc":  "🔖: experimental ",
		"v1.0.0-devel.1": "🔖: experimental ",
		"v1.0.0-alpha":   "🔖: experimental ",
	} {
		t.Run(version, func(t *testing.T) {
			assert.Equal(t, releasePrefix(exver.MustParse(version)), prefix)

			tag, ok := releaseTag(prefix + version)
			assert.Assert(t, ok)
			assert.Equal(t, tag, version)
		})
	}

	_, ok := releaseTag("👷: start v1.0.1-devel development cycle")
	assert.Assert(t, !ok)
}

// TestVerBumpRerunAfterFailedPreReleasePush reruns the pre-releases whose
// push failed: the release candidate of sub and the experimental version of
// the root module.
func TestVerBumpRerunAfterFailedPreReleasePush(t *testing.T) {
	for _, tc := range []struct{ module, tag string }{
		{module: "sub", tag: "sub/v1.0.0-rc.2"},
		{module: ".", tag: "v0.1.0-devel.1"},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			r := defaultRepo(t)
			opt := VerBumpOption{Target: TargetPreRelease}

			var calls [][]string

			failing := opt
			failing.Git = failingGit(&calls, "push", 1)

			_, err := r.bump(tc.module, failing)
			assert.ErrorContains(t, err, "injected failure")

			_, err = r.bump(tc.module, opt)
			assert.ErrorContains(
				t,
				err,
				"the tag "+tc.tag+" is not on origin; an earlier run stopped before its push",
			)
		})
	}
}

// TestVerBumpRerunAfterFailedPush reruns a release whose push failed.
// The rerun starts from the next development version and would release the
// version after it while the first tag stays local.
func TestVerBumpRerunAfterFailedPush(t *testing.T) {
	r := defaultRepo(t)

	var calls [][]string

	_, err := r.bump(".", VerBumpOption{Release: true, Git: failingGit(&calls, "push", 1)})
	assert.ErrorContains(t, err, "injected failure")

	_, err = r.bump(".", VerBumpOption{Release: true})
	assert.ErrorContains(
		t,
		err,
		"the tag v0.1.0 is not on origin; an earlier run stopped before its push. "+
			"Push it first with git push --atomic origin main refs/tags/v0.1.0",
	)
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.1-devel")
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "v0.1.0")

	// --skip-push contacts no remote and does not ask for the tag there.
	res, err := r.bump(".", VerBumpOption{Release: true, Config: skipPush()})
	assert.NilError(t, err)
	assert.Equal(t, res.Tag, "v0.1.1")
}

func TestVerBumpRerunAfterFailedTag(t *testing.T) {
	r := defaultRepo(t)

	var calls [][]string

	_, err := r.bump(".", VerBumpOption{Release: true, Git: failingGit(&calls, "tag", 3)})
	assert.ErrorContains(t, err, "injected failure")

	// The work tree holds v0.1.0, so the rerun bumps it further.
	_, err = r.bump(".", VerBumpOption{Target: TargetPatch, Config: skipPush()})
	assert.ErrorContains(t, err, "of v0.1.0 has no tag; an earlier run stopped before tagging it")
	assert.DeepEqual(t, r.log(), []string{"🔖: release v0.1.0", "init"})
}

func TestVerBumpTagOnRemoteOnly(t *testing.T) {
	r := defaultRepo(t)
	r.git(r.dir, "push", "-q", "origin", "HEAD:refs/tags/v0.1.0")

	_, err := r.bump(".", VerBumpOption{Release: true})
	assert.ErrorContains(t, err, "the tag v0.1.0 exists on origin already")
	assert.Equal(t, r.version("internal/libver/libver.go"), "v0.1.0-devel")
	assert.DeepEqual(t, r.log(), []string{"init"})

	// A tag whose name only ends with the tag is a different tag.
	r = defaultRepo(t)
	r.git(r.dir, "push", "-q", "origin", "HEAD:refs/tags/x/v0.1.0")

	_, err = r.bump(".", VerBumpOption{Release: true})
	assert.NilError(t, err)
}

func TestVerBumpDetachedHead(t *testing.T) {
	r := defaultRepo(t)
	r.git(r.dir, "checkout", "-q", "--detach")

	all, err := r.bumpAll(VerBumpOption{Modules: []string{"."}, Release: true, DryRun: true})
	assert.NilError(t, err)

	res := all.Modules[0]
	assert.Equal(t, res.Branch, "")
	assert.DeepEqual(t, res.Pushed, []string{"v0.1.0"})
	assert.Equal(t, len(all.Warnings), 1)
	assert.ErrorContains(t, all.Warnings[0], "find the branch to push")

	_, err = r.bump(".", VerBumpOption{Release: true})
	assert.ErrorContains(t, err, "find the branch to push")
	assert.DeepEqual(t, r.log(), []string{"init"})
}

func TestVerBumpReleaseSubjectWithoutVersion(t *testing.T) {
	r := defaultRepo(t)
	r.git(r.dir, "commit", "-q", "--allow-empty", "-m", "🔖: release notes")

	_, err := r.bump(".", VerBumpOption{Release: true})
	assert.NilError(t, err)
	assert.Equal(t, r.git(r.dir, "tag", "--list"), "v0.1.0")
}

func TestVerBumpLocalRunsContactNoRemote(t *testing.T) {
	cases := map[string]VerBumpOption{
		"skip-push": {Release: true, Config: skipPush()},
		"no-commit": {Release: true, NoCommit: true},
	}

	for name, opt := range cases {
		t.Run(name, func(t *testing.T) {
			r := defaultRepo(t)

			var calls [][]string

			opt.Git = failingGit(&calls, "none", 1)

			_, err := r.bump(".", opt)
			assert.NilError(t, err)

			remote := opiter.SlicesValues(calls).
				Filter(func(args []string) bool { return args[0] == "ls-remote" || args[0] == "push" }).
				Count()
			assert.Equal(t, remote, 0)
		})
	}
}
