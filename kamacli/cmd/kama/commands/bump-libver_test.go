package commands

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

func TestBumpLibverCommandDryRun(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"internal/libver/libver.go": "package libver\n\n//kama:textmod v, format=\"ver\"\n" +
			"const Version = \"v0.1.0-devel\"\n",
	}

	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		assert.NilError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		assert.NilError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	t.Chdir(t.TempDir())

	// --skip-push and --dry-run call no git at all.
	stdout, _, err := execute(t,
		"-C", dir, "--config", filepath.Join(dir, "absent.json"),
		"bump-libver", "--id", "v", "--skip-push", "--dry-run", "--target", "minor", "--release",
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.2.0
tag:     v0.2.0
next:    v0.2.1-devel
would commit: 🔖: release v0.2.0
would commit: 👷: start v0.2.1-devel development cycle
push skipped (--skip-push)
dry run: nothing changed
`)

	stdout, _, err = execute(t,
		"-C", dir, "--config", filepath.Join(dir, "absent.json"),
		"bump-libver", "--id", "v", "--skip-push", "--dry-run", "--target", "prerelease",
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.1.0-devel.1
tag:     v0.1.0-devel.1
would commit: 🔖: experimental v0.1.0-devel.1
push skipped (--skip-push)
dry run: nothing changed
`)

	stdout, _, err = execute(t,
		"-C", dir, "--config", filepath.Join(dir, "absent.json"),
		"bump-libver", "--id", "v", "--skip-push", "--dry-run", "--target", "rc",
	)
	assert.NilError(t, err)
	assert.Equal(t, stdout, `current: v0.1.0-devel (internal/libver/libver.go)
new:     v0.1.0-rc.1
tag:     v0.1.0-rc.1
would commit: 🔖: release candidate v0.1.0-rc.1
push skipped (--skip-push)
dry run: nothing changed
`)

	_, _, err = execute(
		t,
		"--config",
		filepath.Join(dir, "absent.json"),
		"bump-libver",
		"--target",
		"micro",
	)
	assert.ErrorContains(t, err, `unknown target "micro"`)
}
