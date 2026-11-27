package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

// spec opens the working directory, copies it down unchanged and carries a
// key no spec knows.
const spec = `version: 1
typo: true
steps:
  root:
    proc: overlayfs.open
  final:
    proc: overlayfs.copy_down
    in: root
`

func execute(t *testing.T, args ...string) (string, string, error) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	cmd := rootCmd()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()

	return stdout.String(), stderr.String(), err
}

func TestRunCommand(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "kama.yaml"), []byte(spec), 0o644))
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(spec), 0o644))

	noConfig := filepath.Join(dir, "absent.json")

	// -C changes the process directory; t.Chdir restores it.
	t.Chdir(t.TempDir())

	_, stderr, err := execute(t, "-C", dir, "--config", noConfig, "run")
	assert.NilError(t, err)
	assert.Equal(t, stderr, "warning: kamasimple: kama.yaml: workflow: unknown key: typo\n")

	_, stderr, err = execute(t, "--config", noConfig, "run", "-v", "other.yaml")
	assert.NilError(t, err)
	assert.Assert(t, bytes.Contains([]byte(stderr), []byte("root: done")), stderr)

	_, _, err = execute(t, "--config", noConfig, "run", "missing.yaml")
	assert.ErrorContains(t, err, "missing.yaml")
}
