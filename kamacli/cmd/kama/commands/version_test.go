package commands

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestVersionCommand(t *testing.T) {
	stdout, stderr, err := execute(t, "version")
	assert.NilError(t, err)
	assert.Equal(t, stderr, "")
	assert.Assert(t, strings.HasPrefix(stdout, "version:     "), stdout)

	flagOut, flagErr, err := execute(t, "--version")
	assert.NilError(t, err)
	assert.Equal(t, flagErr, "")
	assert.Equal(t, flagOut, stdout)
}
