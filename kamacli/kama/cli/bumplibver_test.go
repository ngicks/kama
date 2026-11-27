package cli

import (
	"strings"
	"testing"

	"github.com/ngicks/go-common/exver"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamacli/kama"
)

func TestBumpLibver(t *testing.T) {
	var b strings.Builder

	BumpLibver(&b, kama.BumpLibverResult{
		File:    "sub/internal/libver/libver.go",
		Current: exver.MustParse("v1.0.0-rc.1"),
		New:     exver.MustParse("v1.0.0-rc.2"),
		Tag:     "sub/v1.0.0-rc.2",
		Commits: []string{"🔖: release sub/v1.0.0-rc.2"},
		Remote:  "origin",
		Pushed:  []string{"main", "sub/v1.0.0-rc.2"},
	})
	assert.Equal(t, b.String(), `current: v1.0.0-rc.1 (sub/internal/libver/libver.go)
new:     v1.0.0-rc.2
tag:     sub/v1.0.0-rc.2
commit: 🔖: release sub/v1.0.0-rc.2
push:   main, sub/v1.0.0-rc.2 to origin
`)

	b.Reset()
	BumpLibver(&b, kama.BumpLibverResult{
		File:     "internal/libver/libver.go",
		Current:  exver.MustParse("v0.1.0-devel"),
		New:      exver.MustParse("v0.1.0"),
		NoCommit: true,
	})
	assert.Equal(t, b.String(), `current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.1.0
rewrite internal/libver/libver.go; commit, tag and push skipped (--no-commit)
`)
}

func stoppedRelease() kama.BumpLibverResult {
	return kama.BumpLibverResult{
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

func TestBumpLibverStoppedAtPush(t *testing.T) {
	res := stoppedRelease()
	res.Done = []kama.Step{
		kama.StepRewrite, kama.StepStage, kama.StepCommit, kama.StepTag,
		kama.StepRewriteNext, kama.StepStageNext, kama.StepCommitNext,
	}

	var b strings.Builder

	BumpLibverStopped(&b, res)
	assert.Equal(t, b.String(), `bump-libver stopped before it finished; it undid nothing.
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
to finish by hand, run:
  git push --atomic origin main refs/tags/v0.1.0
or to undo by hand, run:
  git tag -d v0.1.0
  git reset --hard HEAD~2
`)
}

func TestBumpLibverStoppedAtCommit(t *testing.T) {
	res := stoppedRelease()
	res.Module = "sub"
	res.File = "sub/internal/libver/libver.go"
	res.Tag = "sub/v0.1.0"
	res.Commits = []string{"🔖: release sub/v0.1.0", "👷: start sub/v0.1.1-devel development cycle"}
	res.Pushed = []string{"main", "sub/v0.1.0"}
	res.Done = []kama.Step{kama.StepRewrite, kama.StepStage}

	var b strings.Builder

	BumpLibverStopped(&b, res)
	assert.Equal(t, b.String(), `bump-libver stopped before it finished; it undid nothing.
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
to finish by hand, run:
  git commit -m '🔖: release sub/v0.1.0'
  git tag -a -m sub/v0.1.0 -- sub/v0.1.0
  kama bump-libver --no-commit --id libver --set v0.1.1-devel sub
  git add -- sub/internal/libver/libver.go
  git commit -m '👷: start sub/v0.1.1-devel development cycle'
  git push --atomic origin main refs/tags/sub/v0.1.0
or to undo by hand, run:
  git checkout HEAD -- sub/internal/libver/libver.go
`)
}
