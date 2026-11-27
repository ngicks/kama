package pathglob

import (
	"path"
	"testing"
	"testing/fstest"

	"gotest.tools/v3/assert"
)

func TestMatch(t *testing.T) {
	fsys := fstest.MapFS{
		"a.json":                 {},
		"schemas/a.json":         {},
		"schemas/b.yaml":         {},
		"schemas/v1/c.json":      {},
		"schemas/v1/deep/d.json": {},
		"other/e.json":           {},
	}

	for _, tc := range []struct {
		pattern string
		want    []string
	}{
		{"*.json", []string{"a.json"}},
		{"schemas/*.json", []string{"schemas/a.json"}},
		{"schemas/**/*.json", []string{
			"schemas/a.json", "schemas/v1/c.json", "schemas/v1/deep/d.json",
		}},
		{"**/*.json", []string{
			"a.json", "other/e.json", "schemas/a.json", "schemas/v1/c.json", "schemas/v1/deep/d.json",
		}},
		{"schemas/**", []string{
			"schemas/a.json", "schemas/b.yaml", "schemas/v1/c.json", "schemas/v1/deep/d.json",
		}},
		{"schemas/*/c.json", []string{"schemas/v1/c.json"}},
		{"schemas/a.json", []string{"schemas/a.json"}},
		{"schemas/[ab].*", []string{"schemas/a.json", "schemas/b.yaml"}},
		{"schemas/v1", nil},
		{"missing/*.json", nil},
		{"schemas/*.toml", nil},
	} {
		got, err := Match(fsys, tc.pattern)
		assert.NilError(t, err, tc.pattern)
		assert.DeepEqual(t, got, tc.want)
	}
}

func TestCheck(t *testing.T) {
	for _, pattern := range []string{
		"../a.json", "/a.json", "a/../b.json", "./a.json", ".", "", "a/[.json",
	} {
		assert.ErrorContains(t, Check(pattern), "pathglob: invalid pattern", pattern)
	}

	_, err := Match(fstest.MapFS{}, "a/[.json")
	assert.ErrorIs(t, err, path.ErrBadPattern)
}

func TestDir(t *testing.T) {
	for pattern, want := range map[string]string{
		"schemas/**/*.json": "schemas",
		"schemas/a.json":    "schemas",
		"a/b/*/c.json":      "a/b",
		"*.json":            ".",
		"a.json":            ".",
		"**/a.json":         ".",
	} {
		assert.Equal(t, Dir(pattern), want, pattern)
	}

	assert.Assert(t, HasMeta("a/*.json"))
	assert.Assert(t, !HasMeta("a/b.json"))
}
