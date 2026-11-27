package kama

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ngicks/option/und"
	"gotest.tools/v3/assert"
)

func lookupIn(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	assert.NilError(t, os.WriteFile(path, []byte(content), 0o644))

	return path
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, warnings, err := LoadConfig(LoadConfigOption{
		Path:      filepath.Join(t.TempDir(), "absent.json"),
		LookupEnv: lookupIn(nil),
	})
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0)
	assert.DeepEqual(t, cfg, DefaultConfig())
}

func TestLoadConfigLayers(t *testing.T) {
	path := writeFile(t, "config.yaml", `
run:
  spec: file.yaml
bump_libver:
  id: file-id
  remote: upstream
  skip_push: true
`)

	cfg, warnings, err := LoadConfig(LoadConfigOption{
		Path: path,
		LookupEnv: lookupIn(map[string]string{
			"KAMA_BUMP_LIBVER_ID":        "env-id",
			"KAMA_BUMP_LIBVER_SKIP_PUSH": "false",
		}),
		Flags: ConfigPartial{
			BumpLibver: und.Defined(BumpLibverConfigPartial{Remote: und.Defined("flag-remote")}),
		},
	})
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0)
	assert.DeepEqual(t, cfg, Config{
		Run: RunConfig{Spec: "file.yaml"},
		BumpLibver: BumpLibverConfig{
			Id:          "env-id",
			DevelSuffix: "devel",
			Remote:      "flag-remote",
			SkipPush:    false,
		},
	})
}

func TestLoadConfigPathFromEnv(t *testing.T) {
	path := writeFile(t, "kama.json", `{"run": {"spec": "from-env.yaml"}}`)

	cfg, _, err := LoadConfig(
		LoadConfigOption{LookupEnv: lookupIn(map[string]string{"KAMA_CONF": path})},
	)
	assert.NilError(t, err)
	assert.Equal(t, cfg.Run.Spec, "from-env.yaml")
}

func TestLoadConfigUnknownKeys(t *testing.T) {
	path := writeFile(
		t,
		"config.json",
		`{"nope": 1, "run": {"spek": "x"}, "bump_libver": {"idd": "y"}}`,
	)

	cfg, warnings, err := LoadConfig(LoadConfigOption{Path: path, LookupEnv: lookupIn(nil)})
	assert.NilError(t, err)
	assert.DeepEqual(t, cfg, DefaultConfig())

	var got []string

	for _, w := range warnings {
		assert.Assert(t, errors.Is(w, ErrUnknownKey))
		got = append(got, w.Error())
	}

	assert.DeepEqual(t, got, []string{
		"kama: unknown config key: " + path + ": nope",
		"kama: unknown config key: " + path + ": run.spek",
		"kama: unknown config key: " + path + ": bump_libver.idd",
	})
}

func TestLoadConfigErrors(t *testing.T) {
	_, _, err := LoadConfig(LoadConfigOption{
		Path:      writeFile(t, "config.json", `{"run": {"spec": 1}}`),
		LookupEnv: lookupIn(nil),
	})
	assert.ErrorContains(t, err, "parse config")

	_, _, err = LoadConfig(LoadConfigOption{
		Path:      filepath.Join(t.TempDir(), "absent.json"),
		LookupEnv: lookupIn(map[string]string{"KAMA_BUMP_LIBVER_SKIP_PUSH": "maybe"}),
	})
	assert.ErrorContains(t, err, "KAMA_BUMP_LIBVER_SKIP_PUSH")
}
