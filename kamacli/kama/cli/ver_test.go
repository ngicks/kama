package cli

import (
	"strings"
	"testing"

	"github.com/ngicks/go-common/exver"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamacli/kama"
)

func TestVerLs(t *testing.T) {
	res := kama.VerLsResult{Modules: []kama.VerModule{
		{Dir: "kamaruntime", Updated: true},
		{
			Dir:     "kamalib",
			Src:     exver.MustParse("v0.1.1-devel"),
			HasSrc:  true,
			Vcs:     exver.MustParse("v0.1.0"),
			HasVcs:  true,
			Deps:    []string{"kamaruntime"},
			Updated: true,
		},
		{
			Dir:    "kamacli",
			Src:    exver.MustParse("v0.0.0-devel"),
			HasSrc: true,
			Deps:   []string{"kamalib", "kamaruntime"},
		},
	}}

	var b strings.Builder

	VerLs(&b, res)
	assert.Equal(t, b.String(), `kamaruntime  -             tagged -       updated
kamalib      v0.1.1-devel  tagged v0.1.0  updated  deps kamaruntime
kamacli      v0.0.0-devel  tagged -                deps kamalib,kamaruntime
`)

	b.Reset()
	assert.NilError(t, VerLsJson(&b, res))
	assert.Equal(t, b.String(), `{
  "kamaruntime": {
    "update": true
  },
  "kamalib": {
    "ver": "v0.1.1-devel",
    "ver_src": "v0.1.1-devel",
    "ver_vcs": "v0.1.0",
    "update": true,
    "deps": [
      "kamaruntime"
    ]
  },
  "kamacli": {
    "ver": "v0.0.0-devel",
    "ver_src": "v0.0.0-devel",
    "deps": [
      "kamalib",
      "kamaruntime"
    ]
  }
}
`)
}

func TestVerBump(t *testing.T) {
	var b strings.Builder

	VerBump(&b, kama.VerBumpResult{
		Modules: []kama.ModuleBump{
			{
				Dir:     "sub",
				Module:  "sub",
				File:    "sub/internal/libver/libver.go",
				Current: exver.MustParse("v1.0.0-rc.1"),
				New:     exver.MustParse("v1.0.0-rc.2"),
				Tag:     "sub/v1.0.0-rc.2",
				Commits: []string{"🔖: release candidate sub/v1.0.0-rc.2"},
				Remote:  "origin",
				Pushed:  []string{"main", "sub/v1.0.0-rc.2"},
			},
			{
				Dir:     "app",
				Module:  "app",
				File:    "app/internal/libver/libver.go",
				Current: exver.MustParse("v0.1.0-devel"),
				New:     exver.MustParse("v0.2.0-devel"),
				Pins:    []kama.Pin{{Dir: "sub", Module: "sub", Version: "v1.0.0-rc.2"}},
				Commits: []string{"👷: start app/v0.2.0-devel development cycle"},
				Remote:  "origin",
				Pushed:  []string{"main"},
			},
		},
		Skipped: []kama.VerSkip{{Dir: "other", Version: "v1.0.0"}},
		DryRun:  true,
	})
	assert.Equal(t, b.String(), `module:  sub
current: v1.0.0-rc.1 (sub/internal/libver/libver.go)
new:     v1.0.0-rc.2
tag:     sub/v1.0.0-rc.2
would commit: 🔖: release candidate sub/v1.0.0-rc.2
would push:   main, sub/v1.0.0-rc.2 to origin

module:  app
current: v0.1.0-devel (app/internal/libver/libver.go)
new:     v0.2.0-devel
would pin:    sub at v1.0.0-rc.2
would commit: 📦(app): pin sub at v1.0.0-rc.2
would commit: 👷: start app/v0.2.0-devel development cycle
would push:   main to origin
skipped: other is v1.0.0 already
dry run: nothing changed
`)

	b.Reset()
	VerBump(&b, kama.VerBumpResult{Modules: []kama.ModuleBump{{
		Dir:      ".",
		File:     "internal/libver/libver.go",
		Current:  exver.MustParse("v0.1.0-devel"),
		New:      exver.MustParse("v0.1.0"),
		NoCommit: true,
	}}})
	assert.Equal(t, b.String(), `module:  .
current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.1.0
rewrite internal/libver/libver.go; commit, tag and push skipped (--no-commit)
`)
}

func stoppedRelease() kama.ModuleBump {
	return kama.ModuleBump{
		Dir:     ".",
		Id:      "libver",
		File:    "internal/libver/libver.go",
		Current: exver.MustParse("v0.1.0-devel"),
		New:     exver.MustParse("v0.1.0"),
		Tag:     "v0.1.0",
		Next:    exver.MustParse("v0.1.1-devel"),
		HasNext: true,
		Commits: []string{"🔖: release v0.1.0", "👷: start v0.1.1-devel development cycle"},
		Remote:  "origin",
		Pushed:  []string{"main", "v0.1.0"},
		Branch:  "main",
	}
}

func TestVerBumpStoppedAtPush(t *testing.T) {
	res := stoppedRelease()
	res.Done = []kama.Step{
		kama.StepRewrite, kama.StepStage, kama.StepCommit, kama.StepTag,
		kama.StepRewriteNext, kama.StepStageNext, kama.StepCommitNext,
	}

	var b strings.Builder

	VerBumpStopped(&b, kama.VerBumpResult{
		Modules: []kama.ModuleBump{res},
		Release: true,
		Config:  kama.DefaultConfig().Ver,
	})
	assert.Equal(t, b.String(), `ver bump stopped before it finished; it undid nothing.

stopped: .
done:
  rewrote internal/libver/libver.go to v0.1.0
  staged internal/libver/libver.go
  committed 🔖: release v0.1.0
  tagged v0.1.0 locally
  rewrote internal/libver/libver.go to v0.1.1-devel
  staged internal/libver/libver.go
  committed 👷: start v0.1.1-devel development cycle
not done:
  push main, v0.1.0 to origin

to finish by hand, run from the repository root:
  git push --atomic origin main refs/tags/v0.1.0

or to undo by hand, run from the repository root:
  git tag -d v0.1.0
  git reset --hard HEAD~2

after undoing by hand, continue from the repository root with:
  kama ver bump --release .

`)
}

func TestVerBumpStoppedAtCommit(t *testing.T) {
	res := stoppedRelease()
	res.Dir = "sub"
	res.Module = "sub"
	res.File = "sub/internal/libver/libver.go"
	res.Tag = "sub/v0.1.0"
	res.Commits = []string{"🔖: release sub/v0.1.0", "👷: start sub/v0.1.1-devel development cycle"}
	res.Pushed = []string{"main", "sub/v0.1.0"}
	res.Done = []kama.Step{kama.StepRewrite, kama.StepStage}

	var b strings.Builder

	VerBumpStopped(&b, kama.VerBumpResult{
		Modules: []kama.ModuleBump{res},
		Release: true,
		Config:  kama.DefaultConfig().Ver,
	})
	assert.Equal(t, b.String(), `ver bump stopped before it finished; it undid nothing.

stopped: sub
done:
  rewrote sub/internal/libver/libver.go to v0.1.0
  staged sub/internal/libver/libver.go
not done:
  commit 🔖: release sub/v0.1.0
  tag sub/v0.1.0
  rewrite sub/internal/libver/libver.go to v0.1.1-devel
  stage sub/internal/libver/libver.go
  commit 👷: start sub/v0.1.1-devel development cycle
  push main, sub/v0.1.0 to origin

to finish by hand, run from the repository root:
  git commit -m '🔖: release sub/v0.1.0'
  git tag -a -m sub/v0.1.0 -- sub/v0.1.0
  kama ver bump --no-commit --id libver --input '{"sub":{"ver":"v0.1.1-devel"}}'
  git add -- sub/internal/libver/libver.go
  git commit -m '👷: start sub/v0.1.1-devel development cycle'
  git push --atomic origin main refs/tags/sub/v0.1.0

or to undo by hand, run from the repository root:
  git checkout HEAD -- sub/internal/libver/libver.go

after undoing by hand, continue from the repository root with:
  kama ver bump --release sub

`)
}

// TestVerBumpStoppedAtPin reports a stop in the pins of the third module
// after the first two finished, with a fourth not started. The pins of a
// module share one go get, one go mod tidy and one commit.
func TestVerBumpStoppedAtPin(t *testing.T) {
	app := kama.ModuleBump{
		Dir:     "app",
		Module:  "app",
		Id:      "libver",
		File:    "app/internal/libver/libver.go",
		Current: exver.MustParse("v0.1.0-devel"),
		New:     exver.MustParse("v0.1.0-devel.1"),
		Tag:     "app/v0.1.0-devel.1",
		Pins: []kama.Pin{
			{Dir: "lib", Module: "lib", Path: "github.com/t/lib", Version: "v0.1.0-devel.1"},
			{Dir: "util", Module: "util", Path: "github.com/t/util", Version: "v0.2.0"},
		},
		Commits: []string{"🔖: experimental app/v0.1.0-devel.1"},
		Remote:  "origin",
		Pushed:  []string{"main", "app/v0.1.0-devel.1"},
		Branch:  "main",
		GoSum:   true,
		Done:    []kama.Step{kama.StepPinGet},
	}

	var b strings.Builder

	tool := kama.ModuleBump{
		Dir:      "tool",
		Module:   "tool",
		New:      exver.MustParse("v1.0.0"),
		Explicit: true,
	}

	VerBumpStopped(&b, kama.VerBumpResult{
		Modules:  []kama.ModuleBump{{Dir: "lib"}, {Dir: "util"}, app, tool},
		Finished: 2,
		Target:   kama.TargetPreRelease,
		Config:   kama.DefaultConfig().Ver,
	})
	assert.Equal(t, b.String(), `ver bump stopped before it finished; it undid nothing.

finished, pushed:
  lib
  util

stopped: app
done:
  required github.com/t/lib@v0.1.0-devel.1, github.com/t/util@v0.2.0 in app/go.mod
not done:
  tidy app/go.mod
  stage app/go.mod and go.sum
  commit 📦(app): pin lib at v0.1.0-devel.1, util at v0.2.0
  rewrite app/internal/libver/libver.go to v0.1.0-devel.1
  stage app/internal/libver/libver.go
  commit 🔖: experimental app/v0.1.0-devel.1
  tag app/v0.1.0-devel.1
  push main, app/v0.1.0-devel.1 to origin

not started:
  tool

to finish by hand, run from the repository root:
  GOWORK=off go -C app mod tidy
  git add -- app/go.mod app/go.sum
  git commit -m '📦(app): pin lib at v0.1.0-devel.1, util at v0.2.0'
  kama ver bump --no-commit --id libver --input '{"app":{"ver":"v0.1.0-devel.1"}}'
  git add -- app/internal/libver/libver.go
  git commit -m '🔖: experimental app/v0.1.0-devel.1'
  git tag -a -m app/v0.1.0-devel.1 -- app/v0.1.0-devel.1
  git push --atomic origin main refs/tags/app/v0.1.0-devel.1

after finishing by hand, continue from the repository root with:
  kama ver bump --input '{"tool":{"ver":"v1.0.0"}}'

or to undo by hand, run from the repository root:
  git checkout HEAD -- app/go.mod app/go.sum

after undoing by hand, continue from the repository root with:
  kama ver bump --target prerelease --input '{"app":{"update":true},"tool":{"ver":"v1.0.0"}}'

`)

	b.Reset()

	app.Done = nil
	VerBumpStopped(&b, kama.VerBumpResult{
		Modules:  []kama.ModuleBump{{Dir: "lib"}, app},
		Finished: 1,
		Target:   kama.TargetPreRelease,
		Config:   kama.DefaultConfig().Ver,
	})
	assert.Assert(
		t,
		strings.Contains(
			b.String(),
			"  GOWORK=off go -C app get github.com/t/lib@v0.1.0-devel.1 github.com/t/util@v0.2.0\n"+
				"  GOWORK=off go -C app mod tidy\n",
		),
		b.String(),
	)

	app.Done = []kama.Step{kama.StepPinGet}

	// A module without a go.sum at HEAD has the one go mod tidy wrote
	// removed instead.
	app.GoSum = false

	b.Reset()
	VerBumpStopped(&b, kama.VerBumpResult{
		Modules: []kama.ModuleBump{app},
		Target:  kama.TargetPreRelease,
		Config:  kama.DefaultConfig().Ver,
	})
	assert.Assert(
		t,
		strings.HasSuffix(b.String(), `or to undo by hand, run from the repository root:
  git checkout HEAD -- app/go.mod
  rm -f -- app/go.sum

after undoing by hand, continue from the repository root with:
  kama ver bump --target prerelease app

`),
		b.String(),
	)
}

// TestVerBumpStoppedFinishedState tells what the finished modules of a
// run without push are, and repeats the flags of the run.
func TestVerBumpStoppedFinishedState(t *testing.T) {
	cfg := kama.DefaultConfig().Ver
	cfg.Id = "v"
	cfg.SkipPush = true

	stopped := kama.ModuleBump{
		Dir:     "b",
		Module:  "b",
		File:    "b/v.go",
		Commits: []string{"👷: start b/v0.2.0-devel development cycle"},
		Done:    []kama.Step{kama.StepRewrite},
	}

	for name, c := range map[string]struct {
		res   kama.VerBumpResult
		state string
		cmd   string
	}{
		"skip-push": {
			res:   kama.VerBumpResult{SkipPush: true, Target: kama.TargetMinor, Config: cfg},
			state: "finished, committed locally (--skip-push):",
			cmd:   "kama ver bump --id v --skip-push --target minor b",
		},
		"no-commit": {
			res: kama.VerBumpResult{
				NoCommit: true,
				Release:  true,
				Config:   kama.DefaultConfig().Ver,
			},
			state: "finished, versions rewritten (--no-commit):",
			cmd:   "kama ver bump --no-commit --release b",
		},
	} {
		t.Run(name, func(t *testing.T) {
			stopped := stopped
			stopped.NoCommit = c.res.NoCommit
			stopped.SkipPush = c.res.SkipPush
			c.res.Modules = []kama.ModuleBump{{Dir: "a", Module: "a"}, stopped}
			c.res.Finished = 1

			var b strings.Builder

			VerBumpStopped(&b, c.res)

			out := b.String()
			assert.Assert(t, strings.Contains(out, c.state+"\n  a\n"), out)
			assert.Assert(t, !strings.Contains(out, "pushed"), out)
			assert.Assert(
				t,
				strings.HasSuffix(out, "continue from the repository root with:\n  "+c.cmd+"\n\n"),
				out,
			)
		})
	}
}
