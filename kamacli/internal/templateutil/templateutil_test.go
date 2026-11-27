package templateutil

import (
	"maps"
	"slices"
	"testing"

	"github.com/ngicks/opiter"
	"gotest.tools/v3/assert"
)

func TestFuncDocsMatchFuncMap(t *testing.T) {
	documented := opiter.WrapSeq(slices.Values(FuncDocs())).
		Map(func(d FuncDoc) string { return d.Name }).
		Collect(slices.Sorted)

	assert.DeepEqual(t, documented, slices.Sorted(maps.Keys(FuncMap())))
}

func TestJson(t *testing.T) {
	got, err := Json(map[string]int{"a": 1})
	assert.NilError(t, err)
	assert.Equal(t, got, "{\n  \"a\": 1\n}")
}
