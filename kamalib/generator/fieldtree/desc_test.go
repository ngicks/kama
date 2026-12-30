package fieldtree

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
)

var (
	longAscii = strings.Repeat("abcdefghij", 13)
	longCjk   = strings.Repeat("日本語", 24)
)

var descSrc = strings.NewReplacer(
	"{ASCII}", longAscii,
	"{CJK}", longCjk,
).Replace(`package p

//kama:fieldtree d
type D struct {
	// First line of the doc.
	// Second line of the doc.
	Multi int ` + "`json:\"multi\"`" + `
	// One sentence. Another sentence.
	Sentences int ` + "`json:\"sentences\"`" + `
	Line int ` + "`json:\"line\"`" + ` // line  comment as written
	//kama:skip
	DirectiveOnly int ` + "`json:\"directive_only\"`" + ` // from the line comment
	/*
		Block comment first line.
		Block comment second line.
	*/
	Block int ` + "`json:\"block\"`" + `
	// {ASCII}
	Ascii int ` + "`json:\"ascii\"`" + `
	// {CJK}
	Cjk int ` + "`json:\"cjk\"`" + `
	None int ` + "`json:\"none\"`" + `
}

//kama:fieldtree narrow, desc_width=20
type Narrow struct {
	// This description is longer than twenty columns.
	A int ` + "`json:\"a\"`" + `
	B int ` + "`json:\"b\"`" + ` // fits in twenty
}

//kama:fieldtree zero, desc_width=0
type Zero struct {
	// {ASCII}
	A int ` + "`json:\"a\"`" + `
}
`)

func TestDescription(t *testing.T) {
	texts, warnings, err := gen(t, map[string]string{"p/p.go": descSrc}, nil)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	for _, tc := range []struct {
		id, key, want string
	}{
		{"d", "multi", "First line of the doc."},
		{"d", "sentences", "One sentence. Another sentence."},
		{"d", "line", "line  comment as written"},
		{"d", "directive_only", "from the line comment"},
		{"d", "block", "Block comment first line."},
		{"d", "ascii", longAscii[:119] + "…"},
		{"d", "cjk", strings.Repeat("日本語", 19) + "日本…"},
		{"d", "none", ""},
		{"narrow", "a", "This description is…"},
		{"narrow", "b", "fits in twenty"},
		{"zero", "a", longAscii[:119] + "…"},
	} {
		t.Run(tc.id+"."+tc.key, func(t *testing.T) {
			assert.Equal(t, descOf(t, texts[tc.id], tc.key), tc.want)
		})
	}
}

// descOf returns the description of the line of tree whose key path is
// key.
func descOf(t *testing.T, tree, key string) string {
	t.Helper()

	for l := range strings.Lines(tree) {
		l = strings.TrimSuffix(l, "\n")

		rest, ok := strings.CutSuffix(l, "  ("+key+")")
		if !ok {
			continue
		}

		_, desc, ok := strings.Cut(rest, "# ")
		assert.Assert(t, ok, "%q", l)

		return strings.TrimSpace(desc)
	}

	t.Fatalf("no line of key %s in\n%s", key, tree)

	return ""
}

func TestClip(t *testing.T) {
	family := "👨‍👩‍👧"

	for _, tc := range []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{"fits", "abcde", 5, "abcde"},
		{"one over", "abcdef", 5, "abcd…"},
		{"trailing spaces", "abc   defgh", 6, "abc…"},
		{"cjk", "日本語テキスト", 6, "日本…"},
		{"cjk odd room", "日本語テキスト", 7, "日本語…"},
		{"zwj sequence would split", "ab" + family + "cd", 4, "ab…"},
		{"zwj sequence fits", "ab" + family + "cd", 5, "ab" + family + "…"},
		{"combining mark", "café au lait", 5, "café…"},
		{"limit one", "abc", 1, "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := clip(tc.in, tc.limit)
			assert.Equal(t, got, tc.want)
			assert.Assert(t, width(got) <= tc.limit, "%q", got)
			assert.Assert(t, strings.HasPrefix(tc.in, strings.TrimSuffix(got, "…")), "%q", got)
		})
	}
}

func TestDescWidthErrors(t *testing.T) {
	const src = `package p

//kama:fieldtree negative, desc_width=-1
type A struct{ X int }

//kama:fieldtree float, desc_width=1.5
type B struct{ X int }

//kama:fieldtree str, desc_width="20"
type C struct{ X int }
`

	q := modulePath + gentest.InlineDir(t) + "/p"

	_, _, err := gen(t, map[string]string{"p/p.go": src}, map[string]Target{
		"typed": {Type: q + ".A", DescWidth: -3},
	})
	assert.ErrorIs(t, err, ErrDirective)
	assert.ErrorIs(t, err, ErrTarget)

	for _, msg := range []string{
		"desc_width -1 is negative",
		"desc_width 1.5 is no integer",
		`desc_width "20" is no integer`,
		"types.typed: desc_width -3 is negative",
	} {
		assert.ErrorContains(t, err, msg)
	}

	inst, err := NewProc().Instantiate(context.Background(), true)
	assert.NilError(t, err)
	assert.ErrorContains(
		t,
		inst.(*instance).Param(
			ProcParam{Types: map[string]Target{"a": {Type: "x.T", DescWidth: -1}}},
		),
		"types.a: desc_width -1 is negative",
	)

	var p ProcParam
	assert.NilError(t, json.Unmarshal([]byte(`{"types":{"a":{"type":"x.T","desc_width":20}}}`), &p))
	assert.Equal(t, p.Types["a"].DescWidth, 20)
	assert.Assert(
		t,
		json.Unmarshal([]byte(`{"types":{"a":{"type":"x.T","desc_width":1.5}}}`), &p) != nil,
	)
}
