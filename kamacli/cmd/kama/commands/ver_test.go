package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// verRepo writes files into a new git repository with one commit. git runs
// apart from the configuration of the user and from a repository a caller
// may run in.
func verRepo(t *testing.T, files map[string]string) string {
	t.Helper()

	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			t.Setenv(k, "")
			assert.NilError(t, os.Unsetenv(k))
		}
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GOPROXY", "off")

	dir := t.TempDir()

	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		assert.NilError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		assert.NilError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "."},
		{
			"-c", "user.name=kama test", "-c", "user.email=kama@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "-q", "-m", "init",
		},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir

		out, err := cmd.CombinedOutput()
		assert.NilError(t, err, string(out))
	}

	return dir
}

func TestVerCommands(t *testing.T) {
	libver := func(v string) string {
		return "package libver\n\n//kama:textmod v, format=\"ver\"\nconst Version = \"" + v + "\"\n"
	}

	dir := verRepo(t, map[string]string{
		"go.mod":                          "module github.com/t/m\n\ngo 1.22\n",
		"internal/libver/libver.go":       libver("v0.1.0-devel"),
		"sub/go.mod":                      "module github.com/t/m/sub\n\ngo 1.22\n",
		"sub/internal/libver/libver.go":   libver("v1.0.0-rc.1"),
		"other/go.mod":                    "module github.com/t/other\n\ngo 1.22\n",
		"other/internal/libver/libver.go": libver("v2.0.0-devel"),
	})
	noConfig := filepath.Join(dir, "absent.json")

	t.Chdir(t.TempDir())

	stdout, _, err := execute(t, "-C", dir, "--config", noConfig, "ver", "ls", "--id", "v")
	assert.NilError(t, err)
	assert.Equal(t, stdout, `.      v0.1.0-devel  tagged -  updated
other  v2.0.0-devel  tagged -  updated
sub    v1.0.0-rc.1   tagged -  updated
`)

	stdout, _, err = execute(t,
		"-C", dir, "--config", noConfig, "ver", "ls", "--id", "v", "--format", "json", "sub",
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `{
  "sub": {
    "ver": "v1.0.0-rc.1",
    "ver_src": "v1.0.0-rc.1",
    "update": true
  }
}
`)

	// --skip-push and --dry-run contact no remote.
	stdout, _, err = execute(
		t,
		"-C",
		dir,
		"--config",
		noConfig,
		"ver",
		"bump",
		"--id",
		"v",
		"--skip-push",
		"--dry-run",
		"--target",
		"minor",
		"--release",
		".",
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `module:  .
current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.2.0
tag:     v0.2.0
next:    v0.2.1-devel
would commit: 🔖: release v0.2.0
would commit: 👷: start v0.2.1-devel development cycle
push skipped (--skip-push)
dry run: nothing changed
`)

	stdout, _, err = execute(t,
		"-C", dir, "--config", noConfig,
		"ver", "bump", "--id", "v", "--skip-push", "--dry-run", "--target", "rc",
		"--input", `{"sub": {}, "other": {"ver": "v2.0.0"}}`,
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `module:  other
current: v2.0.0-devel (other/internal/libver/libver.go)
new:     v2.0.0
tag:     other/v2.0.0
next:    v2.0.1-devel
would commit: 🔖: release other/v2.0.0
would commit: 👷: start other/v2.0.1-devel development cycle
push skipped (--skip-push)

module:  sub
current: v1.0.0-rc.1 (sub/internal/libver/libver.go)
new:     v1.0.0-rc.2
tag:     sub/v1.0.0-rc.2
would commit: 🔖: release candidate sub/v1.0.0-rc.2
push skipped (--skip-push)
dry run: nothing changed
`)

	_, _, err = execute(t, "-C", dir, "--config", noConfig, "ver", "bump", "--target", "micro")
	assert.ErrorContains(t, err, `unknown target "micro"`)

	_, _, err = execute(t, "-C", dir, "--config", noConfig, "ver", "ls", "--format", "yaml")
	assert.ErrorContains(t, err, `unknown --format "yaml"`)
}
