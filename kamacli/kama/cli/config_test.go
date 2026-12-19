package cli

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamacli/kama"
)

func TestRenderConfig(t *testing.T) {
	var b strings.Builder
	assert.NilError(t, RenderConfig(&b, kama.DefaultConfig(), ""))
	assert.Equal(t, b.String(), `{
  "run": {
    "spec": "kama.yaml",
    "allow_type_errors": false
  },
  "ver": {
    "id": "libver",
    "devel_suffix": "devel",
    "remote": "origin",
    "skip_push": false,
    "exclude": []
  }
}
`)

	b.Reset()
	assert.NilError(t, RenderConfig(&b, kama.DefaultConfig(), "{{.Ver.Remote}}"))
	assert.Equal(t, b.String(), "origin\n")

	assert.ErrorContains(t, RenderConfig(&b, kama.DefaultConfig(), "{{.Nope}}"), "--format")
}
