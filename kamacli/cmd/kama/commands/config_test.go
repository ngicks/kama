package commands

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

func TestConfigCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	assert.NilError(t, os.WriteFile(path, []byte(`{"run": {"spec": "x.yaml"}, "typo": 1}`), 0o644))

	var stdout, stderr bytes.Buffer

	cmd := rootCmd()
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"config", "--config", path, "--format", "{{.Run.Spec}}"})

	assert.NilError(t, cmd.Execute())
	assert.Equal(t, stdout.String(), "x.yaml\n")
	assert.Equal(t, stderr.String(), "warning: kama: unknown config key: "+path+": typo\n")
}
