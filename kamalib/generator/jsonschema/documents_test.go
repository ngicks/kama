package jsonschema

import (
	"context"
	jsonv2 "encoding/json/v2"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/ngicks/opiter"
	"github.com/ngicks/option/und"
	"go.yaml.in/yaml/v4"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/utils/genopt"
	"github.com/ngicks/kama/kamalib/generator/utils/gentest"
	"github.com/ngicks/kama/kamalib/pkg/jsonschema"
	"github.com/ngicks/kama/kamalib/workflow"
)

// TestProcRunDocuments generates the documents of a directory into a
// package of a sibling directory that holds no Go file. The documents refer
// to each other by relative references, by URLs the uri of the set maps,
// and in a cycle, and the package builds after validate.generate.
func TestProcRunDocuments(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"schemas/money.json": `{"type": "object", "properties": {
			"amount": {"type": "integer", "minimum": 0},
			"currency": {"$ref": "#/$defs/Currency"}},
			"required": ["amount"],
			"$defs": {"Currency": {"type": "string", "pattern": "^[A-Z]{3}$"}}}`,
		"schemas/v1/order.json": `{"type": "object", "properties": {
			"total": {"$ref": "../money.json"},
			"buyer": {"$ref": "https://example.com/schemas/party.json"}}}`,
		"schemas/party.json": `{"type": "object", "properties": {
			"name": {"type": "string"},
			"partner": {"$ref": "party.json"},
			"owes": {"$ref": "money.json#/$defs/Currency"}}}`,
		"schemas/notes.txt": "not a schema",
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files:  Globs{inline(t, "schemas/**/*.json")},
		OutDir: inline(t, "gen"),
		Uri:    "https://example.com/schemas/",
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	got, err := fs.ReadFile(f.FS(), inline(t, "gen/gen.kama_jsonschema.go"))
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(got)), " ")
	for _, want := range []string{
		"package gen", "type Money struct", "type MoneyCurrency string", "type Party struct",
		"type Order struct", "Total opt.Option[Money]", "Partner *Party",
		"Owes opt.Option[MoneyCurrency]",
	} {
		assert.Assert(t, strings.Contains(spaced, want), "%s: %s", want, got)
	}

	validateFs(t, f, false)
}

// TestProcRunDocumentsDefaultUri generates documents without uri. A file is
// known by / followed by its path, so relative references between the
// files resolve, and a file declaring an $id of its own still takes the
// name of its file. Two sets of one out_dir go to one file.
func TestProcRunDocumentsDefaultUri(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"a/pet.json": `{"$id": "https://example.com/animal.json", "type": "object",
			"properties": {"name": {"type": "string"}}}`,
		"b/tag.json": `{"type": "object", "properties": {
			"pet": {"$ref": "../a/pet.json"}, "kind": {"$ref": "kind.json"}}}`,
		"b/kind.json": `{"type": "string", "enum": ["cat"]}`,
	})

	r := runProc(t, f, documentsParam(
		DocumentSet{
			Files:   Globs{inline(t, "a/*.json")},
			OutDir:  inline(t, "out"),
			Package: "types",
		},
		DocumentSet{
			Files:  Globs{inline(t, "b/tag.json"), inline(t, "b/kind.json")},
			OutDir: inline(t, "out"),
		},
	), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	got, err := fs.ReadFile(f.FS(), inline(t, "out/types.kama_jsonschema.go"))
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(got)), " ")
	for _, want := range []string{
		"package types", "type Pet struct", "type Tag struct", "type Kind string",
	} {
		assert.Assert(t, strings.Contains(spaced, want), "%s: %s", want, got)
	}

	validateFs(t, f, false)
}

// TestProcRunDocumentsWithPackage generates documents into a directory
// holding a package written by hand, next to a package naming its schema
// file by a directive. The set maps its uri for the schema file of that
// package too.
func TestProcRunDocumentsWithPackage(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"api/kama_jsonschema.json": `{"title": "pet", "type": "object", "properties": {
			"tag": {"$ref": "https://example.com/t/tag.json"}}}`,
		"my-types/doc.go":  "// Package types is written by hand.\npackage types\n",
		"schemas/tag.json": `{"type": "string", "maxLength": 3}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files: Globs{inline(t, "schemas/*.json")}, OutDir: inline(t, "my-types"),
		Uri: "https://example.com/t/",
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	for _, name := range []string{"api/api.kama_jsonschema.go", "my-types/types.kama_jsonschema.go"} {
		_, err := fs.Stat(f.FS(), inline(t, name))
		assert.NilError(t, err, name)
	}

	validateFs(t, f, false)
}

// TestProcRunDocumentsNoMatch warns about a pattern matching no file and
// generates from the files the other patterns match.
func TestProcRunDocumentsNoMatch(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go":       "package api\n",
		"schemas/tag.json": `{"type": "string"}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files:  Globs{inline(t, "schemas/*.json"), inline(t, "none/*.json")},
		OutDir: inline(t, "gen"),
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 1, "%v", r.Warnings)
	assert.ErrorIs(t, r.Warnings[0], ErrNoMatch)
	assert.ErrorContains(t, r.Warnings[0], "documents 0: "+inline(t, "none/*.json"))

	_, err := fs.Stat(f.FS(), inline(t, "gen/gen.kama_jsonschema.go"))
	assert.NilError(t, err)
}

func TestProcRunDocumentsFails(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		sets  func(t *testing.T) []DocumentSet
		is    error
		msg   func(t *testing.T) string
	}{
		{
			name:  "file matched by two sets",
			files: map[string]string{"s/a.json": `{"type": "string"}`},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")},
					{Files: Globs{inline(t, "s/a.json")}, OutDir: inline(t, "gen")},
				}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return "documents 0 and 1 both match " + inline(t, "s/a.json") +
					" and generate into " + inline(t, "gen")
			},
		},
		{
			name:  "file outside dir",
			files: map[string]string{"s/a.json": `{"type": "string"}`},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{{
					Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen"),
					Uri: "https://example.com/", Dir: inline(t, "other"),
				}}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return "documents 0: " + inline(
					t,
					"s/a.json",
				) + " lies outside dir " + inline(
					t,
					"other",
				)
			},
		},
		{
			name: "package mismatch",
			files: map[string]string{
				"s/a.json": `{"type": "string"}`,
				"gen/x.go": "package x\n",
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{{
					Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen"), Package: "gen",
				}}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return `documents name the package "gen" for ` + inline(t, "gen") +
					`, whose Go files declare the package "x"`
			},
		},
		{
			name:  "base name no package name",
			files: map[string]string{"s/a.json": `{"type": "string"}`},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "my-gen")},
				}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return "the base name of " + inline(
					t,
					"my-gen",
				) + " is no package name; set package"
			},
		},
		{
			name: "package with a schema file",
			files: map[string]string{
				"s/a.json":                 `{"type": "string"}`,
				"gen/gen.go":               "package gen\n",
				"gen/kama_jsonschema.json": procSchema,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return "has the schema file " + inline(t, "gen/kama_jsonschema.json") +
					", and the documents param generates into its directory " + inline(t, "gen") +
					" too; generate a package from one of them"
			},
		},
		{
			name: "one Go name",
			files: map[string]string{
				"s/a.json":   `{"type": "object"}`,
				"t/s/a.json": `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{
						Files:  Globs{inline(t, "s/a.json")},
						OutDir: inline(t, "gen"),
						Uri:    "https://x.test/",
					},
					{
						Files:  Globs{inline(t, "t/s/a.json")},
						OutDir: inline(t, "gen"),
						Uri:    "https://y.test/",
					},
				}
			},
			is:  ErrConflict,
			msg: func(*testing.T) string { return "both give the Go name A" },
		},
		{
			name: "one retrieval URI",
			files: map[string]string{
				"s/a/b.json": `{"type": "object"}`,
				"t/b.json":   `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{
						Files:  Globs{inline(t, "s/**/*.json")},
						OutDir: inline(t, "gen"),
						Uri:    "https://x.test/",
					},
					{
						Files:  Globs{inline(t, "t/*.json")},
						OutDir: inline(t, "gen"),
						Uri:    "https://x.test/a/",
					},
				}
			},
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return inline(t, "s/a/b.json") + " and " + inline(t, "t/b.json") +
					` both have the retrieval URI "https://x.test/a/b.json"`
			},
		},
		{
			name:  "boolean schema",
			files: map[string]string{"s/a.json": `true`},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			is:  ErrUnsupported,
			msg: func(t *testing.T) string { return inline(t, "s/a.json") + " is a boolean schema" },
		},
		{
			name: "unmapped reference",
			files: map[string]string{
				"s/a.json": `{"type": "object", "properties": {"b": {"$ref": "https://z.test/b.json"}}}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			is: ErrUnsupported,
			msg: func(*testing.T) string {
				return `reference "https://z.test/b.json" to "https://z.test/b.json": ` +
					"no remote covers the URI; the generator reads local files only"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.files["api/api.go"] = "package api\n"

			_, err := runProcErr(
				t,
				procFs(t, tc.files),
				documentsParam(tc.sets(t)...),
				gentest.Now(),
			)
			assert.ErrorIs(t, err, tc.is)
			assert.ErrorContains(t, err, tc.msg(t))
		})
	}
}

func TestProcParamDocuments(t *testing.T) {
	for _, tc := range []struct {
		sets []DocumentSet
		err  string
	}{
		{[]DocumentSet{{OutDir: "gen"}}, "documents 0: no files"},
		{[]DocumentSet{{Files: Globs{"../a/*.json"}, OutDir: "gen"}}, `invalid pattern "../a/*.json"`},
		{[]DocumentSet{{Files: Globs{"/a/*.json"}, OutDir: "gen"}}, `invalid pattern "/a/*.json"`},
		{[]DocumentSet{{Files: Globs{"a/[.json"}, OutDir: "gen"}}, `element "[.json"`},
		{[]DocumentSet{{Files: Globs{"a.json"}}}, "documents 0: no out_dir"},
		{[]DocumentSet{{Files: Globs{"a.json"}, OutDir: "../gen"}}, `invalid out_dir "../gen"`},
		{[]DocumentSet{{Files: Globs{"a.json"}, OutDir: "gen", Package: "a-b"}}, `package name "a-b"`},
		{
			[]DocumentSet{{Files: Globs{"a.json"}, OutDir: "gen", Uri: "https://x.test/s"}},
			`uri "https://x.test/s" does not end in /`,
		},
		{[]DocumentSet{{Files: Globs{"a.json"}, OutDir: "gen", Dir: "s"}}, `dir "s" without uri`},
		{
			[]DocumentSet{{Files: Globs{"a.json"}, OutDir: "gen", Uri: "https://x.test/", Dir: "../s"}},
			`invalid dir "../s"`,
		},
		{
			[]DocumentSet{
				{Files: Globs{"a.json"}, OutDir: "gen", Package: "a"},
				{Files: Globs{"b.json"}, OutDir: "./gen", Package: "b"},
			},
			`documents 0 and 1 generate into gen but name packages "a" and "b"`,
		},
		{
			[]DocumentSet{
				{Files: Globs{"a/*.json"}, OutDir: "gen", Uri: "https://x.test/"},
				{Files: Globs{"b/*.json"}, OutDir: "gen2", Uri: "https://x.test/"},
			},
			`documents 0 and 1 map the uri "https://x.test/" to a and b`,
		},
	} {
		err := newInstance(t, gentest.Now()).Param(documentsParam(tc.sets...))
		assert.ErrorIs(t, err, ErrOptions)
		assert.ErrorContains(t, err, tc.err)
	}
}

// TestProcParamDocumentsSpec builds a spec as the workflow does: files take
// a string or a list, and a key no field of a set names is a warning.
func TestProcParamDocumentsSpec(t *testing.T) {
	var spec workflow.Spec
	assert.NilError(t, yaml.Unmarshal([]byte(`
version: 1
steps:
  root: {proc: overlayfs.open}
  load: {proc: packages.load, in: root}
  types:
    proc: jsonschema.generate
    in: load
    out: root
    param:
      documents:
        - {files: "a/*.json", out_dir: gen, uri: "https://x.test/", dri: a}
        - {files: [b/*.json, c/**/*.json], out_dir: gen}
`), &spec))

	g, err := spec.Build(context.Background(), workflow.DefaultRegistry)
	assert.NilError(t, err)

	got := opiter.SlicesValues(g.Warnings()).
		Map(error.Error).
		Collect(slices.Sorted)

	assert.DeepEqual(t, got, []string{"workflow: unknown key: steps.types.param.documents.0.dri"})

	var p ProcParamPartial
	assert.NilError(t, jsonv2.Unmarshal([]byte(`{"documents": [
		{"files": "a/*.json", "out_dir": "gen"},
		{"files": ["b/*.json", "c/**/*.json"], "out_dir": "gen"}]}`), &p))
	assert.DeepEqual(t, opiter.SlicesValues(p.Documents.Value()).
		Map(func(d DocumentSet) []string { return d.Files }).
		CollectSlice(),
		[][]string{{"a/*.json"}, {"b/*.json", "c/**/*.json"}},
	)
}

func TestRemotesOfDocuments(t *testing.T) {
	got := remotes(ProcParam{
		Remotes: []Remote{{Uri: "https://r.test/", Dir: "r"}},
		Documents: []DocumentSet{
			{Files: Globs{"schemas/v1/*.json", "schemas/v2/**/*.json"}},
			{Files: Globs{"*.json"}},
			{Files: Globs{"s/*.json"}, Uri: "https://x.test/"},
			{Files: Globs{"s/**/*.json"}, Uri: "https://y.test/", Dir: "s/t"},
		},
	})
	assert.DeepEqual(t, got, []Remote{
		{Uri: "https://r.test/", Dir: "r"},
		{Uri: "/schemas/", Dir: "schemas"},
		{Uri: "/", Dir: "."},
		{Uri: "https://x.test/", Dir: "s"},
		{Uri: "https://y.test/", Dir: "s/t"},
	})
}

func documentsParam(sets ...DocumentSet) ProcParamPartial {
	return ProcParamPartial{Documents: und.Defined(sets)}
}

// TestGenerateCollection checks the root Options.Collection marks: it
// declares no type, and it must hold embedded documents only.
func TestGenerateCollection(t *testing.T) {
	doc := func(text string) *jsonschema.Schema {
		var s jsonschema.Schema
		assert.NilError(t, jsonv2.Unmarshal([]byte(text), &s))

		return &s
	}

	files, _, err := generateFiles(doc(`{"$defs": {
		"https://x.test/a.json": {"$id": "https://x.test/a.json", "type": "object"},
		"/b.json": {"$id": "https://x.test/other.json", "type": "object"}}}`,
	), Options{Package: "p", Schema: "s", Collection: true})
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(files[0].Content)), " ")
	assert.Assert(t, strings.Contains(spaced, "type A struct"), "%s", spaced)
	assert.Assert(t, strings.Contains(spaced, "type B struct"), "%s", spaced)

	for _, tc := range []struct {
		doc, typeName, msg string
	}{
		{`{"$defs": {}}`, "Root", `type name "Root" for a collection of documents`},
		{`{"title": "x", "$defs": {}}`, "", "the root of a collection holds more than $defs"},
		{
			`{"$defs": {"a": {"type": "object"}}}`, "",
			"$defs/a of the root of a collection is no embedded document",
		},
	} {
		_, _, err := generateFiles(
			doc(tc.doc),
			Options{Package: "p", TypeName: tc.typeName, Collection: true},
		)
		assert.ErrorIs(t, err, ErrOptions)
		assert.ErrorContains(t, err, tc.msg)
	}
}

// TestProcRunDirectivePattern generates the files a pattern of the
// directive of a package matches into the package, as one collection of
// documents whose files refer to each other by relative references.
func TestProcRunDirectivePattern(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "//kama:option-file jsonschema=schemas/**/*.json\n\npackage api\n",
		"api/schemas/pet.json": `{"title": "ignored", "type": "object", "properties": {
			"tag": {"$ref": "v1/tag.json"}}}`,
		"api/schemas/v1/tag.json": `{"type": "object", "properties": {"pet": {"$ref": "../pet.json"}}}`,
	})

	r := runProc(t, f, typeNameParam("Ignored"), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	got, err := fs.ReadFile(f.FS(), inline(t, "api/api.kama_jsonschema.go"))
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(got)), " ")
	for _, want := range []string{
		`schema: "` + inline(t, "api/schemas/**/*.json") + `"`, "type Pet struct", "type Tag struct",
	} {
		assert.Assert(t, strings.Contains(spaced, want), "%s: %s", want, got)
	}

	validateFs(t, f, false)
}

// TestProcRunDirectivePatternNoMatch warns about a pattern of a directive
// that matches no file, and the package generates nothing.
func TestProcRunDirectivePatternNoMatch(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "//kama:option-file jsonschema=schemas/*.json\n\npackage api\n",
	})

	r := runProc(t, f, ProcParamPartial{}, gentest.Now())
	assert.Equal(t, len(r.Warnings), 1, "%v", r.Warnings)
	assert.ErrorIs(t, r.Warnings[0], ErrNoMatch)
	assert.ErrorIs(t, r.Warnings[0], genopt.ErrNoMatch)
	assert.ErrorContains(t, r.Warnings[0], "api.go:1:1: schemas/*.json")

	_, err := fs.Stat(f.FS(), inline(t, "api/api.kama_jsonschema.go"))
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

func TestProcRunDirectivePatternFails(t *testing.T) {
	for _, tc := range []struct {
		directive string
		is        error
		msg       string
	}{
		{
			"jsonschema=s/*.json#/a", genopt.ErrPackageFile,
			`pattern "s/*.json" of jsonschema takes no fragment`,
		},
		{
			"jsonschema=s/*.json jsonschema=b.json", ErrOptions,
			"names a pattern of schema files next to another path; want one",
		},
	} {
		f := procFs(t, map[string]string{
			"api/api.go":   "//kama:option-file " + tc.directive + "\n\npackage api\n",
			"api/s/a.json": `{"type": "object"}`,
			"api/b.json":   `{"type": "object"}`,
		})

		_, err := runProcErr(t, f, ProcParamPartial{}, gentest.Now())
		assert.ErrorIs(t, err, tc.is)
		assert.ErrorContains(t, err, tc.msg)
	}
}
