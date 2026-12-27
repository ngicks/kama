package textmod

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"gotest.tools/v3/assert"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	_ "github.com/ngicks/kama/kamalib/proc/gopackages"
	_ "github.com/ngicks/kama/kamalib/proc/overlayfs"
	"github.com/ngicks/kama/kamalib/workflow"
)

// runReplace runs a Replace on in as base.Prepare does and returns its
// records with the files the run yields.
func runReplace(t *testing.T, in Input) (Records, map[string]string) {
	t.Helper()

	f, staged := stage(t, map[string]string{"p/a.go": kindsSrc})
	in.Pkgs, in.Root = staged.Pkgs, staged.Root

	var rp Replace

	files, warnings, err := gentest.Run(
		context.Background(), rp.Generator(), base.DefaultRegistry(), gentest.Now(), in,
		base.Scope{}, f,
	)
	assert.NilError(t, err)
	assert.Equal(t, len(warnings), 0, "%v", warnings)

	return rp.Records(), gentest.ByBase(files)
}

// cmpValues compares two values by their literal and by the type and the
// printed form of their value: exver.Version holds unexported fields.
var cmpValues = cmp.Comparer(func(a, b Value) bool {
	return a.Literal == b.Literal &&
		fmt.Sprintf("%T %v", a.Value, a.Value) == fmt.Sprintf("%T %v", b.Value, b.Value)
})

func mustVer(t *testing.T, s string) exver.Version {
	t.Helper()

	v, err := exver.Parse(s)
	assert.NilError(t, err)

	return v
}

// TestReplaceRecords applies the mods of every kind and format and reads
// the value before and after each.
func TestReplaceRecords(t *testing.T) {
	records, files := runReplace(t, Input{
		Mods: kindsMods,
		Vars: map[string]any{"suffix": "!", "version": "2.0.0"},
	})
	assert.Equal(t, len(files), 1)

	bigBefore, _ := new(big.Int).SetString("1180591620717411303424", 10)
	bigAfter, _ := new(big.Int).SetString("1180591620717411303425", 10)
	at, err := time.Parse(time.RFC3339, "2026-01-02T03:04:05Z")
	assert.NilError(t, err)

	cases := []struct {
		id            string
		kind          Kind
		format        string
		before, after Value
		edited        bool
	}{
		{"untypedInt", KindInt, "", Value{"3", int64(3)}, Value{"4", int64(4)}, true},
		{"typedInt", KindInt, "", Value{"-5", int64(-5)}, Value{"-6", int64(-6)}, true},
		{
			"big",
			KindInt,
			"",
			Value{bigBefore.String(), bigBefore},
			Value{bigAfter.String(), bigAfter},
			true,
		},
		{"typedFlt", KindFloat, "", Value{"2", 2.0}, Value{"2.5", 2.5}, true},
		{"fltToInt", KindFloat, "", Value{"1.5", 1.5}, Value{"2.0", 2.0}, true},
		{"str", KindString, "", Value{`"hello"`, "hello"}, Value{`"HELLO"`, "HELLO"}, true},
		{"b", KindBool, "", Value{"true", true}, Value{"false", false}, true},
		{
			"ver", KindString, FormatVer,
			Value{`"v0.0.0-devel"`, mustVer(t, "v0.0.0-devel")},
			Value{`"v0.0.0"`, mustVer(t, "v0.0.0")},
			true,
		},
		{
			"at", KindString, FormatDateTime,
			Value{`"2026-01-02T03:04:05Z"`, at},
			Value{`"2026-01-03T15:04:05Z"`, at.Add(36 * time.Hour)},
			true,
		},
		{"noMod", KindInt, "", Value{"1", int64(1)}, Value{"1", int64(1)}, false},
	}

	file := path.Join(gentest.InlineDir(t), "p/a.go")

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			r, ok := records.Lookup(c.id)
			assert.Assert(t, ok)
			assert.Equal(t, r.Kind, c.kind)
			assert.Equal(t, r.Format, c.format)
			assert.Equal(t, r.PackageName, "p")
			assert.Assert(t, strings.HasSuffix(r.Package, "/p"), r.Package)
			assert.Equal(t, r.File, file)
			assert.DeepEqual(t, r.Before, c.before, cmpValues)
			assert.DeepEqual(t, r.After, c.after, cmpValues)
			assert.Equal(t, r.Edited, c.edited)
		})
	}

	first, last := records[0], records[len(records)-1]
	assert.Equal(t, first.Id, "untypedInt")
	assert.Equal(t, first.Name, "UntypedInt")
	assert.Equal(t, [2]int{first.Line, first.Column}, [2]int{5, 1})
	assert.Equal(t, last.Id, "local")
}

// TestReplaceKeepsValue records a mod that keeps the value as not edited.
func TestReplaceKeepsValue(t *testing.T) {
	records, files := runReplace(t, Input{Mods: map[string]string{"str": "{{ .Value }}"}})
	assert.Equal(t, len(files), 0)

	r, ok := records.Lookup("str")
	assert.Assert(t, ok)
	assert.Assert(t, !r.Edited)
	assert.DeepEqual(t, r.After, r.Before, cmpValues)
}

// TestReplaceInspect runs the mods in inspect mode: the records tell the
// edits, and no file is yielded.
func TestReplaceInspect(t *testing.T) {
	records, files := runReplace(t, Input{
		Mods:    kindsMods,
		Vars:    map[string]any{"suffix": "!", "version": "2.0.0"},
		Inspect: true,
	})
	assert.Equal(t, len(files), 0, "%v", files)

	r, ok := records.Lookup("str")
	assert.Assert(t, ok)
	assert.Assert(t, r.Edited)
	assert.Equal(t, r.After.Literal, `"HELLO"`)

	read, files := runReplace(t, Input{Inspect: true})
	assert.Equal(t, len(files), 0)
	assert.Equal(t, len(read), len(records))
	assert.Assert(t, !read[0].Edited)
}

// TestReplaceUnparsedValue records a value that does not parse in its
// format with a nil Value when no mod applies to it, and a later spec of
// a duplicate id as not edited.
func TestReplaceUnparsedValue(t *testing.T) {
	const src = "package p\n\n" +
		"//kama:textmod ver, format=\"ver\"\nconst Ver = \"not a version\"\n\n" +
		"//kama:textmod dup\nconst A = 1\n\n" +
		"//kama:textmod dup\nconst B = 1\n"

	f, in := stage(t, map[string]string{"p/a.go": src})
	in.Mods = map[string]string{"dup": "{{ add .Value 1 }}"}

	var rp Replace

	_, _, err := gentest.Run(
		context.Background(), rp.Generator(), base.DefaultRegistry(), gentest.Now(), in,
		base.Scope{}, f,
	)
	assert.NilError(t, err)

	records := rp.Records()
	assert.Equal(t, len(records), 3)
	assert.DeepEqual(t, records[0].Before, Value{Literal: `"not a version"`}, cmpValues)
	assert.Assert(t, records[1].Edited)
	assert.Equal(t, records[1].Name, "A")
	assert.Assert(t, !records[2].Edited)
	assert.Equal(t, records[2].Name, "B")
}

// TestProcRecordsReachLaterStep runs a graph whose inspect step reads a
// version and whose replace step writes it, read through input, into
// another spec. Go code reads the records of each step from its Proc.
func TestProcRecordsReachLaterStep(t *testing.T) {
	dir := t.TempDir()

	for name, src := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"p/a.go": "package p\n\n" +
			"//kama:textmod ver, format=\"ver\"\nconst Ver = \"v1.2.3\"\n\n" +
			"//kama:textmod copy\nconst Copy = \"\"\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		assert.NilError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		assert.NilError(t, os.WriteFile(p, []byte(src), 0o644))
	}

	g, err := workflow.Spec{Version: workflow.SpecVersion, Steps: map[string]workflow.Step{
		"root": {Proc: "overlayfs.open", Param: map[string]any{"root": dir}},
		"load": {Proc: "packages.load", In: workflow.Names{"root"}},
		"inspect": {
			Proc: ProcKind(), In: workflow.Names{"load"}, Out: workflow.Names{"root"},
			Param: map[string]any{"inspect": true},
		},
		"write": {
			Proc: ProcKind(), In: workflow.Names{"load"}, Out: workflow.Names{"root"},
			Optional: workflow.Names{"inspect"},
			Param: map[string]any{"mods": map[string]any{
				"copy": `{{ (index (input "inspect") 0).Before.Value }}`,
			}},
		},
	}}.Build(t.Context(), workflow.DefaultRegistry)
	assert.NilError(t, err)
	assert.NilError(t, g.Run(t.Context(), workflow.ProgressControl{}))

	inspectProc, ok := g.Proc("inspect")
	assert.Assert(t, ok)

	writeProc, ok := g.Proc("write")
	assert.Assert(t, ok)

	inspected, ok := inspectProc.(*Proc).Records()
	assert.Assert(t, ok)
	assert.Equal(t, len(inspected), 2)
	assert.Assert(t, !inspected[0].Edited)

	written, ok := writeProc.(*Proc).Records()
	assert.Assert(t, ok)

	r, ok := written.Lookup("copy")
	assert.Assert(t, ok)
	assert.Assert(t, r.Edited)
	assert.Equal(t, r.After.Literal, `"v1.2.3"`)

	// The graph copies nothing down.
	b, err := os.ReadFile(filepath.Join(dir, "p/a.go"))
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(string(b), `Copy = "v1.2.3"`))
}
