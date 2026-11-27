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
