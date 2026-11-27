package cli

import (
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
	})
	assert.Equal(t, b.String(), `version:     v0.1.0
commit:      abc (modified)
commit time: 2026-01-02T03:04:05Z
go version:  go1.26
`)

	b.Reset()
	Version(&b, versioninfo.Info{Version: "v0.1.0"})
	assert.Equal(t, b.String(), "version:     v0.1.0\n")
}
