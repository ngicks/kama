package cli

import (
	"runtime/debug"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamacli/internal/versioninfo"
)

func TestVersion(t *testing.T) {
	var b strings.Builder

	Version(&b, versioninfo.Info{
		Version:    "v0.1.0",
		Commit:     "abc",
		CommitTime: "2026-01-02T03:04:05Z",
		Modified:   true,
		GoVersion:  "go1.26",
		BuildFlags: []debug.BuildSetting{
			{Key: "-tags", Value: "a,b"},
			{Key: "CGO_ENABLED", Value: "0"},
		},
	}, "v0.2.0")
	assert.Equal(t, b.String(), `version:     v0.1.0
kamalib:     v0.2.0
commit:      abc (modified)
commit time: 2026-01-02T03:04:05Z
go version:  go1.26
build flags:
  -tags=a,b
  CGO_ENABLED=0
`)

	b.Reset()
	Version(&b, versioninfo.Info{Version: "v0.1.0"}, "v0.2.0")
	assert.Equal(t, b.String(), "version:     v0.1.0\nkamalib:     v0.2.0\n")
}
