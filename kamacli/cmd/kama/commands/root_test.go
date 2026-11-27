package commands

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestRootLogEnvWarning(t *testing.T) {
	t.Setenv("KAMA_LOG_LEVEL", "loud")

	_, stderr, err := execute(t, "version")
	assert.NilError(t, err)
	assert.Assert(t, strings.HasPrefix(stderr, "warning: KAMA_LOG_LEVEL: "), stderr)
}
