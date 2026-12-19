package kama

import (
	"errors"
	"testing"

	"gotest.tools/v3/assert"
)

func TestCommandError(t *testing.T) {
	cause := errors.New("exit status 1")

	err := commandError("go", []string{"mod", "tidy"}, cause, "go: a\n    b\n")
	assert.Assert(t, errors.Is(err, cause))
	assert.Equal(t, err.Error(), "go mod tidy: exit status 1:\n  go: a\n      b")

	err = commandError("git", []string{"push"}, cause, "  \n")
	assert.Equal(t, err.Error(), "git push: exit status 1")
}
