package kama

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/opiter"
	"golang.org/x/mod/modfile"
	"gotest.tools/v3/assert"
)

// fakeGo stands in for the go command and touches no network. go get
// <path>@<version>... sets the requirements in go.mod, turning a commit hash
// into a pseudo-version; go mod tidy does nothing. It records every call in
// calls when it is non-nil.
func fakeGo(t *testing.T, calls *[][]string) Go {
	return func(_ context.Context, dir string, env []string, args ...string) (string, error) {
		if calls != nil {
			*calls = append(*calls, append([]string{filepath.Base(dir)}, args...))
		}

		assert.Assert(t, slices.Contains(env, "GOWORK=off"))

		if len(args) < 2 || args[0] != "get" {
			return "", nil
		}

		name := filepath.Join(dir, "go.mod")

		b, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}

		f, err := modfile.Parse(name, b, nil)
		if err != nil {
			return "", err
		}

		for _, arg := range args[1:] {
			p, v, _ := strings.Cut(arg, "@")
			if !strings.HasPrefix(v, "v") {
				v = "v0.0.0-20000101000000-" + v[:12]
			}

			if err := f.AddRequire(p, v); err != nil {
				return "", err
			}
		}

		out, err := f.Format()
		if err != nil {
			return "", err
		}

		return "", os.WriteFile(name, out, 0o644)
	}
}

// multiRepo holds the module a at v0.1.0-devel, the module b at
// v0.1.0-devel requiring a, and the module c without a mark. The replace
// directive of b keeps the package loader of textmod off the network.
func multiRepo(t *testing.T) testRepo {
	t.Helper()
	t.Setenv("GOPROXY", "off")

	return newTestRepo(t, map[string]string{
		"a/go.mod":                    "module github.com/t/a\n\ngo 1.22\n",
		"a/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
		"b/go.mod": "module github.com/t/b\n\ngo 1.22\n\n" +
			"require github.com/t/a v0.0.0-20000101000000-000000000000\n\n" +
			"replace github.com/t/a => ../a\n",
		"b/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
		"c/go.mod":                    "module github.com/t/c\n\ngo 1.22\n",
		"c/c.go":                      "package c\n",
	})
}

func (r testRepo) ls(opt VerLsOption) VerLsResult {
	r.t.Helper()

	opt.Dir = cmpOr(opt.Dir, r.dir)
	opt.Id = "libver"
	opt.Git = testGit()

	res, err := VerLs(r.t.Context(), opt)
	assert.NilError(r.t, err)

	return res
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func TestVerLs(t *testing.T) {
	r := multiRepo(t)

	res := r.ls(VerLsOption{})

	b, err := MarshalVerDoc(res.Modules)
	assert.NilError(t, err)
	assert.Equal(t, string(b), `{
  "a": {
    "ver": "v0.1.0-devel",
    "ver_src": "v0.1.0-devel",
    "update": true
  },
  "c": {
    "update": true
  },
  "b": {
    "ver": "v0.1.0-devel",
    "ver_src": "v0.1.0-devel",
    "update": true,
    "deps": [
      "a"
    ]
  }
}
`)

	for _, m := range res.Modules {
		assert.Assert(t, m.Updated, m.Dir)
	}

	_, err = r.bumpAll(VerBumpOption{Modules: []string{"a"}, Release: true})
	assert.NilError(t, err)

	res = r.ls(VerLsOption{Modules: []string{"a", "c"}})
	assert.Equal(t, len(res.Modules), 2)

	a := res.Modules[0]
	assert.Equal(t, a.Src.String(), "v0.1.1-devel")
	assert.Equal(t, a.Vcs.String(), "v0.1.0")

	v, _ := a.Ver()
	assert.Equal(t, v.String(), "v0.1.1-devel")
	assert.Assert(t, !a.Updated)
	assert.Equal(t, a.SrcFile, "a/internal/libver/libver.go")
	assert.Assert(t, res.Modules[1].Updated)

	// From a subdirectory the keys are relative to it.
	res = r.ls(VerLsOption{Dir: filepath.Join(r.dir, "a")})
	assert.Equal(t, len(res.Modules), 1)
	assert.Equal(t, res.Modules[0].Dir, ".")
	assert.Equal(t, res.Modules[0].Module, "a")
	assert.Equal(t, res.Modules[0].Vcs.String(), "v0.1.0")
}

func TestVerLsSkipsAndDepth(t *testing.T) {
	r := newTestRepo(t, map[string]string{
		"go.mod":                "module github.com/t/m\n\ngo 1.22\n",
		"testdata/x/go.mod":     "module github.com/t/x\n\ngo 1.22\n",
		"_skip/go.mod":          "module github.com/t/s\n\ngo 1.22\n",
		".hidden/go.mod":        "module github.com/t/h\n\ngo 1.22\n",
		"vendor/v/go.mod":       "module github.com/t/v\n\ngo 1.22\n",
		"d1/d2/go.mod":          "module github.com/t/d\n\ngo 1.22\n",
		"d1/d2/d3/go.mod":       "module github.com/t/d3\n\ngo 1.22\n",
		"d1/d2/d3/d4/d5/go.mod": "module github.com/t/d5\n\ngo 1.22\n",
	})

	dirs := func(res VerLsResult) []string {
		return opiter.SlicesValues(res.Modules).
			Map(func(m VerModule) string { return m.Dir }).
			CollectSlice()
	}

	assert.DeepEqual(
		t,
		dirs(r.ls(VerLsOption{})),
		[]string{".", "d1/d2", "d1/d2/d3", "d1/d2/d3/d4/d5"},
	)
	assert.DeepEqual(t, dirs(r.ls(VerLsOption{MaxDepth: 3})), []string{".", "d1/d2", "d1/d2/d3"})

	// An explicit directory is listed although the walk skips it.
	assert.DeepEqual(
		t,
		dirs(r.ls(VerLsOption{Modules: []string{"testdata/x"}})),
		[]string{"testdata/x"},
	)
}

func TestUnfetchable(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"example.invalid/x", true},
		{"foo/bar", true},
		{"localhost/x", true},
		{"x.test/y", true},
		{"a.example/b", true},
		{"my.localhost/b", true},
		{"example.com/a", true},
		{"example.org/x", true},
		{"sub.example.net/y", true},
		{"github.com/a/b", false},
		{"myexample.com/a", false},
		{"example.com.evil.dev/a", false},
	} {
		assert.Equal(t, unfetchable(tc.path), tc.want, tc.path)
	}
}

// excludeRepo holds the root module at v0.1.0, tagged, with a nested
// fixture of an unfetchable path in suite and a nested module in tools.
func excludeRepo(t *testing.T) testRepo {
	t.Helper()
	t.Setenv("GOPROXY", "off")

	r := newTestRepo(t, map[string]string{
		"go.mod": "module github.com/t/m\n\ngo 1.22\n\n" +
			"require github.com/t/m/tools v0.0.0-20000101000000-000000000000\n\n" +
			"replace github.com/t/m/tools => ./tools\n",
		"internal/libver/libver.go":       libverSrc("v0.1.0"),
		"suite/go.mod":                    "module example.invalid/suite\n\ngo 1.22\n",
		"suite/s.go":                      "package suite\n",
		"tools/go.mod":                    "module github.com/t/m/tools\n\ngo 1.22\n",
		"tools/internal/libver/libver.go": libverSrc("v0.1.0"),
	})
	r.git(r.dir, "tag", "v0.1.0")

	return r
}

func TestVerLsExclude(t *testing.T) {
	r := excludeRepo(t)

	// The files of the excluded modules still do not count as changes of
	// the root module.
	for _, name := range []string{"suite/s.go", "tools/internal/libver/libver.go"} {
		p := filepath.Join(r.dir, filepath.FromSlash(name))
		assert.NilError(t, os.WriteFile(p, []byte("package x\n\n// changed\n"), 0o644))
	}

	r.git(r.dir, "commit", "-q", "-am", "change nested modules")

	res := r.ls(VerLsOption{})
	assert.Equal(t, len(res.Modules), 2)
	assert.Equal(t, res.Modules[0].Dir, "tools")
	assert.Equal(t, res.Modules[1].Dir, ".")
	assert.DeepEqual(t, res.Modules[1].Deps, []string{"tools"})
	assert.Assert(t, !res.Modules[1].Updated)
	assert.Equal(t, len(res.Warnings), 0)

	res = r.ls(VerLsOption{Exclude: []string{"too*"}})
	assert.Equal(t, len(res.Modules), 1)
	assert.Equal(t, res.Modules[0].Dir, ".")
	assert.Equal(t, len(res.Modules[0].Deps), 0)
	assert.Assert(t, !res.Modules[0].Updated)

	// A pattern matches the whole directory.
	res = r.ls(VerLsOption{Exclude: []string{"too"}})
	assert.Equal(t, len(res.Modules), 2)

	// Naming an excluded module warns and skips it.
	res = r.ls(VerLsOption{Modules: []string{"suite", "tools"}, Exclude: []string{"tools"}})
	assert.Equal(t, len(res.Modules), 0)
	assert.Equal(t, len(res.Warnings), 2)
	assert.ErrorContains(
		t,
		res.Warnings[0],
		"suite has the module path example.invalid/suite, "+
			"which cannot be fetched over the network; skipped",
	)
	assert.ErrorContains(
		t,
		res.Warnings[1],
		`tools is excluded by the ver.exclude pattern "tools"; skipped`,
	)

	_, err := VerLs(t.Context(), VerLsOption{
		Dir:     r.dir,
		Id:      "libver",
		Exclude: []string{"[a"},
		Git:     testGit(),
	})
	assert.ErrorContains(t, err, `ver.exclude: pattern "[a"`)
}

func TestVerBumpExclude(t *testing.T) {
	r := excludeRepo(t)

	cfg := DefaultConfig().Ver
	cfg.Exclude = []string{"tools"}

	for _, opt := range []VerBumpOption{
		{Modules: []string{"suite", "tools"}},
		{Input: `{"suite": {}, "tools": {}}`},
	} {
		opt.Config = cfg
		opt.Target = TargetPatch
		opt.DryRun = true

		res, err := r.bumpAll(opt)
		assert.NilError(t, err)
		assert.Equal(t, len(res.Modules), 0)
		assert.Equal(t, len(res.Warnings), 2)
		assert.ErrorContains(t, res.Warnings[0], "suite has the module path example.invalid/suite")
		assert.ErrorContains(t, res.Warnings[1], "tools is excluded by the ver.exclude pattern")
	}

	// The root module neither depends on nor pins the excluded tools.
	res, err := r.bumpAll(VerBumpOption{
		Modules: []string{"."},
		Config:  cfg,
		Target:  TargetPatch,
		DryRun:  true,
	})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"."})
	assert.Equal(t, len(res.Modules[0].Pins), 0)
}

func TestParseVerDoc(t *testing.T) {
	doc, warnings, err := ParseVerDoc([]byte(`{
		"a": {"ver": "v1.0.0", "vr": "x"},
		"b/c": {"deps": ["a"], "nope": 1}
	}`))
	assert.NilError(t, err)
	assert.Equal(t, doc["a"].Ver, "v1.0.0")
	assert.DeepEqual(t, doc["b/c"].Deps, []string{"a"})

	got := opiter.SlicesValues(warnings).
		Map(error.Error).
		CollectSlice()
	assert.DeepEqual(t, got, []string{
		"the version document: unknown member a.vr",
		"the version document: unknown member b/c.nope",
	})
}

func TestVerBumpModulesInOrder(t *testing.T) {
	r := multiRepo(t)

	var (
		gitCalls [][]string
		goCalls  [][]string
	)

	res, err := r.bumpAll(VerBumpOption{
		Release: true,
		Git:     failingGit(&gitCalls, "none", 1),
		Go:      fakeGo(t, &goCalls),
	})
	assert.NilError(t, err)
	assert.Equal(t, res.Finished, 2)
	assert.Equal(t, len(res.Modules), 2)

	a, b := res.Modules[0], res.Modules[1]
	assert.Equal(t, a.Dir, "a")
	assert.Equal(t, a.Tag, "a/v0.1.0")
	assert.Equal(t, len(a.Pins), 0)
	assert.Equal(t, b.Tag, "b/v0.1.0")
	assert.DeepEqual(
		t,
		b.Pins,
		[]Pin{{Dir: "a", Module: "a", Path: "github.com/t/a", Version: "v0.1.0"}},
	)

	assert.DeepEqual(t, r.log(), []string{
		"👷: start b/v0.1.1-devel development cycle",
		"🔖: release b/v0.1.0",
		"📦(b): pin a at v0.1.0",
		"👷: start a/v0.1.1-devel development cycle",
		"🔖: release a/v0.1.0",
		"init",
	})
	assert.DeepEqual(t, goCalls, [][]string{
		{"b", "get", "github.com/t/a@v0.1.0"},
		{"b", "mod", "tidy"},
	})

	gomod, err := os.ReadFile(filepath.Join(r.dir, "b", "go.mod"))
	assert.NilError(t, err)
	assert.Assert(
		t,
		strings.Contains(string(gomod), "require github.com/t/a v0.1.0"),
		string(gomod),
	)

	// Each module is pushed on its own, right after its release.
	pushes := opiter.SlicesValues(gitCalls).
		Filter(func(args []string) bool { return args[0] == "push" }).
		CollectSlice()
	assert.DeepEqual(t, pushes, [][]string{
		{"push", "--atomic", "--", "origin", "main", "refs/tags/a/v0.1.0"},
		{"push", "--atomic", "--", "origin", "main", "refs/tags/b/v0.1.0"},
	})
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/a/v0.1.0\nrefs/tags/b/v0.1.0")
	assert.Equal(t, r.git(r.dir, "status", "--porcelain"), "")

	// Nothing changed since, so nothing is selected.
	res, err = r.bumpAll(VerBumpOption{Target: TargetPatch, DryRun: true})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 0)

	// A change of b selects b alone.
	assert.NilError(
		t,
		os.WriteFile(filepath.Join(r.dir, "b", "b.go"), []byte("package b\n"), 0o644),
	)
	r.git(r.dir, "add", ".")
	r.git(r.dir, "commit", "-q", "-m", "change b")

	res, err = r.bumpAll(VerBumpOption{Target: TargetPatch, DryRun: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"b"})

	// A change of a selects a and its dependent b, which pins it.
	assert.NilError(
		t,
		os.WriteFile(filepath.Join(r.dir, "a", "a.go"), []byte("package a\n"), 0o644),
	)
	r.git(r.dir, "add", ".")
	r.git(r.dir, "commit", "-q", "-m", "change a")

	res, err = r.bumpAll(VerBumpOption{Release: true, DryRun: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"a", "b"})
	assert.Equal(t, res.Modules[0].New.String(), "v0.1.1")
	assert.DeepEqual(t, res.Modules[1].Pins, []Pin{
		{Dir: "a", Module: "a", Path: "github.com/t/a", Version: "v0.1.1"},
	})
}

func dirsOf(res VerBumpResult) []string {
	return opiter.SlicesValues(res.Modules).
		Map(func(b ModuleBump) string { return b.Dir }).
		CollectSlice()
}

// TestVerBumpPinsCommitOfUntaggedDependency pins b at the last commit of a,
// whose development version is not tagged.
func TestVerBumpPinsCommitOfUntaggedDependency(t *testing.T) {
	r := multiRepo(t)

	res, err := r.bumpAll(VerBumpOption{Target: TargetMinor, Modules: []string{"a", "b"}})
	assert.NilError(t, err)

	a := res.Modules[0]
	assert.Equal(t, a.Tag, "")
	assert.Equal(t, len(a.Commit), 40)
	assert.Equal(t, res.Modules[1].Pins[0].Version, a.Commit)

	assert.DeepEqual(t, r.log(), []string{
		"👷: start b/v0.2.0-devel development cycle",
		"📦(b): pin a at " + a.Commit,
		"👷: start a/v0.2.0-devel development cycle",
		"init",
	})

	// A module without a tag stays updated after a development bump.
	assert.Assert(t, r.ls(VerLsOption{Modules: []string{"a"}}).Modules[0].Updated)
}

func TestVerBumpSkipPushWithPin(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{Release: true, Config: skipPush()})
	assert.ErrorContains(t, err, "--skip-push: b pins a bumped in this run")
	assert.DeepEqual(t, r.log(), []string{"init"})

	// --no-commit pins nothing and needs no remote.
	res, err := r.bumpAll(VerBumpOption{Release: true, NoCommit: true, Config: skipPush()})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules[1].Pins), 0)
	assert.DeepEqual(t, res.Modules[1].Steps(), []Step{StepRewrite})
}

// TestVerBumpStopsBetweenModules fails the push of b after a finished.
func TestVerBumpStopsBetweenModules(t *testing.T) {
	r := multiRepo(t)

	var calls [][]string

	res, err := r.bumpAll(VerBumpOption{Release: true, Git: failingGit(&calls, "push", 2)})
	assert.ErrorContains(t, err, "b: push: git push: injected failure")
	assert.Equal(t, res.Finished, 1)

	stopped, notStarted, ok := res.Stopped()
	assert.Assert(t, ok)
	assert.Equal(t, stopped.Dir, "b")
	assert.Equal(t, len(notStarted), 0)
	assert.DeepEqual(t, stopped.Done, []Step{
		StepPinGet, StepPinTidy, StepPinStage, StepPinCommit,
		StepRewrite, StepStage, StepCommit, StepTag,
		StepRewriteNext, StepStageNext, StepCommitNext,
	})
	assert.Equal(t, r.remoteRefs(), "refs/heads/main\nrefs/tags/a/v0.1.0")
}

// TestVerBumpPinsTogether bumps a module requiring two modules bumped in
// the run. Its go mod tidy fails unless both requirements are at their new
// versions, as it does when the module imports a package only the new
// version of each has.
func TestVerBumpPinsTogether(t *testing.T) {
	t.Setenv("GOPROXY", "off")

	r := newTestRepo(t, map[string]string{
		"a/go.mod":                    "module github.com/t/a\n\ngo 1.22\n",
		"a/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
		"b/go.mod":                    "module github.com/t/b\n\ngo 1.22\n",
		"b/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
		"c/go.mod": "module github.com/t/c\n\ngo 1.22\n\n" +
			"require (\n" +
			"\tgithub.com/t/a v0.0.0-20000101000000-000000000000\n" +
			"\tgithub.com/t/b v0.0.0-20000101000000-000000000000\n" +
			")\n\n" +
			"replace github.com/t/a => ../a\n\n" +
			"replace github.com/t/b => ../b\n",
		"c/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
	})

	gocmd := fakeGo(t, nil)
	strict := func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		if slices.Equal(args, []string{"mod", "tidy"}) {
			b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
			assert.NilError(t, err)

			f, err := modfile.Parse("go.mod", b, nil)
			assert.NilError(t, err)

			for _, req := range f.Require {
				if req.Mod.Version != "v0.1.0" {
					return "", fmt.Errorf("go mod tidy: %s is at %s", req.Mod.Path, req.Mod.Version)
				}
			}
		}

		return gocmd(ctx, dir, env, args...)
	}

	res, err := r.bumpAll(VerBumpOption{Release: true, Go: strict})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"a", "b", "c"})
	assert.Equal(t, len(res.Modules[2].Pins), 2)
	assert.Assert(t, slices.Contains(r.log(), "📦(c): pin a at v0.1.0, b at v0.1.0"), r.log())
}

// TestVerBumpInputUpdate feeds the document of VerLs back: update bumps a
// module by the target, ignoring its ver, and an entry without update
// whose ver is current is skipped.
func TestVerBumpInputUpdate(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{Modules: []string{"a", "b"}, Release: true})
	assert.NilError(t, err)

	assert.NilError(
		t,
		os.WriteFile(filepath.Join(r.dir, "b", "b.go"), []byte("package b\n"), 0o644),
	)
	r.git(r.dir, "add", ".")
	r.git(r.dir, "commit", "-q", "-m", "change b")

	doc, err := MarshalVerDoc(r.ls(VerLsOption{Modules: []string{"a", "b"}}).Modules)
	assert.NilError(t, err)
	assert.Equal(t, string(doc), `{
  "a": {
    "ver": "v0.1.1-devel",
    "ver_src": "v0.1.1-devel",
    "ver_vcs": "v0.1.0"
  },
  "b": {
    "ver": "v0.1.1-devel",
    "ver_src": "v0.1.1-devel",
    "ver_vcs": "v0.1.0",
    "update": true,
    "deps": [
      "a"
    ]
  }
}
`)

	res, err := r.bumpAll(VerBumpOption{Input: string(doc), Target: TargetPreRelease, DryRun: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"b"})
	assert.Equal(t, res.Modules[0].New.String(), "v0.1.1-devel.1")
	assert.DeepEqual(t, res.Skipped, []VerSkip{{Dir: "a", Version: "v0.1.1-devel"}})

	// update without a target is an error, as an entry without ver is.
	_, err = r.bumpAll(
		VerBumpOption{Input: `{"b": {"ver": "v9.0.0", "update": true}}`, DryRun: true},
	)
	assert.ErrorContains(t, err, "asks to bump b by --target or --release")
}

func TestVerBumpInputDepsDisagree(t *testing.T) {
	r := multiRepo(t)

	path := filepath.Join(r.dir, "vers.json")
	assert.NilError(
		t,
		os.WriteFile(
			path,
			[]byte(`{"b": {"ver": "v0.1.0-devel.1", "deps": ["c"], "x": 1}}`),
			0o644,
		),
	)

	// The file is untracked, so the run stays dry.
	res, err := r.bumpAll(VerBumpOption{Input: "vers.json", DryRun: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"b"})

	got := opiter.SlicesValues(res.Warnings).
		Map(error.Error).
		CollectSlice()
	assert.DeepEqual(t, got, []string{
		"the version document: unknown member b.x",
		"the version document: deps of b are [c], but its go.mod requires [a]",
	})

	// An absolute path below the base directory and the standard input work
	// too.
	res, err = r.bumpAll(VerBumpOption{Input: path, DryRun: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"b"})

	res, err = r.bumpAll(VerBumpOption{
		Input:  "-",
		Stdin:  strings.NewReader(`{"a": {}}`),
		Target: TargetMajor,
		DryRun: true,
	})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"a"})
	assert.Equal(t, res.Modules[0].New.String(), "v1.0.0-devel")
}

func TestUnmarkedPin(t *testing.T) {
	r := newTestRepo(t, map[string]string{
		"c/go.mod": "module github.com/t/c\n\ngo 1.22\n",
		"c/c.go":   "package c\n",
		"d/go.mod": "module github.com/t/d\n\ngo 1.22\n",
	})

	pinned := r.git(r.dir, "rev-parse", "HEAD")

	// d requires c at the commit init, then c changes.
	gomod := "module github.com/t/d\n\ngo 1.22\n\nrequire github.com/t/c v0.0.0-20000101000000-" +
		pinned[:12] + "\n"
	assert.NilError(t, os.WriteFile(filepath.Join(r.dir, "d", "go.mod"), []byte(gomod), 0o644))
	r.git(r.dir, "commit", "-q", "-am", "require c")

	w, err := openWorkspace(t.Context(), r.dir, testGit())
	assert.NilError(t, err)

	defer w.Close()

	pin := func() (Pin, bool) {
		scan, err := scanModules(w, nil, 0, nil)
		assert.NilError(t, err)

		pin, ok, err := unmarkedPin(t.Context(), w, scan.dirs, scan.mods[1], scan.mods[0])
		assert.NilError(t, err)

		return pin, ok
	}

	_, ok := pin()
	assert.Assert(t, !ok)

	assert.NilError(
		t,
		os.WriteFile(filepath.Join(r.dir, "c", "c.go"), []byte("package c\n\n// x\n"), 0o644),
	)
	r.git(r.dir, "commit", "-q", "-am", "change c")

	last := r.git(r.dir, "rev-parse", "HEAD")

	p, ok := pin()
	assert.Assert(t, ok)
	assert.DeepEqual(
		t,
		p,
		Pin{Dir: "c", Module: "c", Path: "github.com/t/c", Version: last, Unmarked: true},
	)
}

// failingGo runs fakeGo and fails the first go get without running it.
func failingGo(t *testing.T) Go {
	gocmd := fakeGo(t, nil)
	failed := false

	return func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		if !failed && len(args) > 0 && args[0] == "get" {
			failed = true
			return "", errors.New("go get: injected failure")
		}

		return gocmd(ctx, dir, env, args...)
	}
}

// TestVerBumpRerunPinsReleasedDependency stops b at its pin after a is
// pushed. The rerun selects b alone and pins it at the tag of a, since the
// pin follows the tags and not the run before.
func TestVerBumpRerunPinsReleasedDependency(t *testing.T) {
	r := multiRepo(t)

	res, err := r.bumpAll(VerBumpOption{Release: true, Go: failingGo(t)})
	assert.ErrorContains(t, err, "injected failure")
	assert.Equal(t, res.Finished, 1)
	assert.Equal(t, r.git(r.dir, "status", "--porcelain"), "")

	res, err = r.bumpAll(VerBumpOption{Release: true})
	assert.NilError(t, err)
	assert.DeepEqual(t, dirsOf(res), []string{"b"})
	assert.DeepEqual(t, res.Modules[0].Pins, []Pin{
		{Dir: "a", Module: "a", Path: "github.com/t/a", Version: "v0.1.0", Stale: true},
	})
	assert.DeepEqual(t, r.log()[:3], []string{
		"👷: start b/v0.1.1-devel development cycle",
		"🔖: release b/v0.1.0",
		"📦(b): pin a at v0.1.0",
	})
}

// TestVerBumpStalePin bumps a alone, then b alone.
func TestVerBumpStalePin(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{Modules: []string{"a", "b"}, Release: true})
	assert.NilError(t, err)

	assert.NilError(
		t,
		os.WriteFile(filepath.Join(r.dir, "a", "a.go"), []byte("package a\n"), 0o644),
	)
	r.git(r.dir, "add", ".")
	r.git(r.dir, "commit", "-q", "-m", "change a")

	gomod := func() string {
		b, err := os.ReadFile(filepath.Join(r.dir, "b", "go.mod"))
		assert.NilError(t, err)

		return string(b)
	}

	before := gomod()

	// The unselected dependent keeps its requirement.
	res, err := r.bumpAll(VerBumpOption{Modules: []string{"a"}, Release: true})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].Tag, "a/v0.1.1")
	assert.Equal(t, gomod(), before)

	// The stale requirement neither updates b nor selects it.
	ls := r.ls(VerLsOption{Modules: []string{"b"}})
	assert.Assert(t, !ls.Modules[0].Updated)

	res, err = r.bumpAll(VerBumpOption{Release: true, DryRun: true})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 0)

	// A dry run shows the pin, and skip-push accepts it: the tag is on the
	// remote already.
	stale := []Pin{{Dir: "a", Module: "a", Path: "github.com/t/a", Version: "v0.1.1", Stale: true}}

	res, err = r.bumpAll(VerBumpOption{
		Modules: []string{"b"},
		Target:  TargetPatch,
		DryRun:  true,
		Config:  skipPush(),
	})
	assert.NilError(t, err)
	assert.DeepEqual(t, res.Modules[0].Pins, stale)

	res, err = r.bumpAll(VerBumpOption{Modules: []string{"b"}, Target: TargetPatch})
	assert.NilError(t, err)
	assert.DeepEqual(t, res.Modules[0].Pins, stale)
	assert.Assert(t, strings.Contains(gomod(), "require github.com/t/a v0.1.1"), gomod())
	assert.Equal(t, r.log()[1], "📦(b): pin a at v0.1.1")
}

// TestVerBumpStalePinNeedsRemoteTag refuses a pin whose tag is local only.
func TestVerBumpStalePinNeedsRemoteTag(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{Modules: []string{"a"}, Release: true, Config: skipPush()})
	assert.NilError(t, err)

	// The check of an unfinished run looks at HEAD and its parent only.
	r.git(r.dir, "commit", "-q", "--allow-empty", "-m", "later")
	r.git(r.dir, "commit", "-q", "--allow-empty", "-m", "later still")

	_, err = r.bumpAll(VerBumpOption{Modules: []string{"b"}, Release: true})
	assert.ErrorContains(t, err, "b: the pin of a needs the tag a/v0.1.0 on origin")
	assert.Equal(t, r.log()[0], "later still")
}

// TestVerBumpUnmarkedDependencyDoesNotSelect keeps b unselected although
// its dependency c, without a mark and so without a tag, is updated.
func TestVerBumpUnmarkedDependencyDoesNotSelect(t *testing.T) {
	t.Setenv("GOPROXY", "off")

	r := newTestRepo(t, map[string]string{
		"b/go.mod": "module github.com/t/b\n\ngo 1.22\n\n" +
			"require github.com/t/c v0.0.0-20000101000000-000000000000\n\n" +
			"replace github.com/t/c => ../c\n",
		"b/internal/libver/libver.go": libverSrc("v0.1.0-devel"),
		"c/go.mod":                    "module github.com/t/c\n\ngo 1.22\n",
		"c/c.go":                      "package c\n",
	})

	_, err := r.bumpAll(VerBumpOption{Release: true})
	assert.NilError(t, err)

	ls := r.ls(VerLsOption{})
	assert.Assert(t, ls.Modules[0].Updated, ls.Modules[0].Dir)
	assert.Assert(t, !ls.Modules[1].Updated, ls.Modules[1].Dir)

	res, err := r.bumpAll(VerBumpOption{Release: true, DryRun: true})
	assert.NilError(t, err)
	assert.Equal(t, len(res.Modules), 0)
}

// TestVerBumpRefusesAfterFailedPush stops the push of b after its release
// commits and tag. A rerun refuses although it has nothing to bump.
func TestVerBumpRefusesAfterFailedPush(t *testing.T) {
	r := multiRepo(t)

	var calls [][]string

	_, err := r.bumpAll(VerBumpOption{Release: true, Git: failingGit(&calls, "push", 2)})
	assert.ErrorContains(t, err, "injected failure")
	assert.Equal(t, r.git(r.dir, "tag", "--list", "b/*"), "b/v0.1.0")

	refusal := "b: the tag b/v0.1.0 is not on origin; an earlier run stopped before its push. " +
		"Push it first with git push --atomic origin main refs/tags/b/v0.1.0, " +
		"or undo it with git tag -d b/v0.1.0 and git reset --hard "

	for name, opt := range map[string]VerBumpOption{
		"input of the released version": {Input: `{"b": {"ver": "v0.1.0"}}`},
		"nothing given":                 {Release: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.bumpAll(opt)
			assert.ErrorContains(t, err, refusal)

			// A dry run checks nothing and shows that nothing is left.
			opt.DryRun = true

			res, err := r.bumpAll(opt)
			assert.NilError(t, err)
			assert.Equal(t, len(res.Modules), 0)
		})
	}
}

func TestVerBumpInputKeys(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{
		Input:  `{"a/": {}, "./a": {}, "b": {}}`,
		Target: TargetPatch,
		DryRun: true,
	})
	assert.ErrorContains(t, err, `the keys "./a" and "a/" name the same module a`)

	_, err = r.bumpAll(VerBumpOption{
		Input:  `{"` + filepath.ToSlash(filepath.Join(r.dir, "a")) + `": {}, "a": {}}`,
		Target: TargetPatch,
		DryRun: true,
	})
	assert.ErrorContains(t, err, "name the same module a")

	_, err = r.bumpAll(VerBumpOption{Input: `{"a": {"ver": "1.0.0"}}`, DryRun: true})
	assert.ErrorContains(t, err, "a: ver 1.0.0: want a leading v")
}

// TestVerBumpRejectsUnpinnableVersion refuses a new version of four
// components that a dependent bumped in the run would have to require.
func TestVerBumpRejectsUnpinnableVersion(t *testing.T) {
	r := multiRepo(t)

	_, err := r.bumpAll(VerBumpOption{Target: TargetExtra, Release: true, DryRun: true})
	assert.ErrorContains(t, err, "b pins a, whose new version v0.1.0.1 is no Go module version")

	// Alone, a needs no pin and keeps the four components.
	res, err := r.bumpAll(VerBumpOption{
		Modules: []string{"a"},
		Target:  TargetExtra,
		Release: true,
		DryRun:  true,
	})
	assert.NilError(t, err)
	assert.Equal(t, res.Modules[0].New.String(), "v0.1.0.1")
}
