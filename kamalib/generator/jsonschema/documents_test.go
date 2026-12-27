package jsonschema

import (
	"context"
	jsonv2 "encoding/json/v2"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ngicks/opiter"
	"github.com/ngicks/option/und"
	"go.yaml.in/yaml/v4"
	"golang.org/x/tools/go/packages"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/genopt"
	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/pkg/gopackages"
	"github.com/ngicks/kama/kamalib/workflow"
)

// thisPackage is the import path of this package, under which the inline
// test directories lie.
const thisPackage = "github.com/ngicks/kama/kamalib/generator/jsonschema"

// TestProcRunDocuments generates the documents of a directory tree into the
// packages of the same tree under a sibling directory that holds no Go
// file, a Go file for each schema file. The documents refer to each other
// by relative references, by URLs the uri of the set maps, in a cycle
// inside one directory and across the directories, and the packages build
// after validate.generate.
func TestProcRunDocuments(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"schemas/money.json": `{"type": "object", "properties": {
			"amount": {"type": "integer", "minimum": 0},
			"currency": {"$ref": "#/$defs/Currency"}},
			"required": ["amount"],
			"$defs": {"Currency": {"type": "string", "pattern": "^[A-Z]{3}$"},
				"Meta": {"maxProperties": 2}}}`,
		"schemas/v1/order.json": `{"type": "object", "properties": {
			"total": {"$ref": "../money.json"},
			"currency": {"$ref": "../money.json#/$defs/Currency"},
			"meta": {"$ref": "../money.json#/$defs/Meta", "minProperties": 1},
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

	for file, wants := range map[string][]string{
		"gen/money.kama_jsonschema.go": {
			"package gen", "type Money struct", "type MoneyCurrency string",
		},
		"gen/party.kama_jsonschema.go": {
			"package gen", "type Party struct", "Partner *Party", "Owes opt.Option[MoneyCurrency]",
		},
		"gen/v1/order.kama_jsonschema.go": {
			"package v1", `"` + thisPackage + "/" + inline(t, "gen") + `"`, "type Order struct",
			"Total opt.Option[gen.Money]", "Buyer opt.Option[gen.Party]",
			"Currency opt.Option[gen.MoneyCurrency]",
			`ref("` + thisPackage + "/" + inline(t, "gen") + `.MoneyMeta")`,
		},
	} {
		got, err := fs.ReadFile(f.FS(), inline(t, file))
		assert.NilError(t, err)

		spaced := strings.Join(strings.Fields(string(got)), " ")
		for _, want := range wants {
			assert.Assert(t, strings.Contains(spaced, want), "%s: %s: %s", file, want, got)
		}
	}

	validateFs(t, f, false)

	// The pattern of the loads above matches the packages the overlay holds
	// alone, so their builds checked the generated packages.
	pkgs, err := gopackages.Load(
		context.Background(),
		f,
		gopackages.Options{Patterns: inlinePatterns(t)},
	)
	assert.NilError(t, err)

	loaded := opiter.SlicesValues(pkgs).
		Map(func(p *packages.Package) string { return p.PkgPath }).
		CollectSlice()
	for _, dir := range []string{"gen", "gen/v1"} {
		assert.Assert(t, slices.Contains(loaded, thisPackage+"/"+inline(t, dir)), "%v", loaded)
	}
}

// TestProcRunDocumentsDefaultUri generates documents without uri. A file is
// known by / followed by its path, so relative references between the
// files resolve, and a file declaring an $id of its own still takes the
// name of its file. Two sets of one out_dir go to one package.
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

	for file, want := range map[string]string{
		"out/pet.kama_jsonschema.go":  "type Pet struct",
		"out/tag.kama_jsonschema.go":  "type Tag struct",
		"out/kind.kama_jsonschema.go": "type Kind string",
	} {
		got, err := fs.ReadFile(f.FS(), inline(t, file))
		assert.NilError(t, err)

		spaced := strings.Join(strings.Fields(string(got)), " ")
		for _, want := range []string{"package types", want} {
			assert.Assert(t, strings.Contains(spaced, want), "%s: %s: %s", file, want, got)
		}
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

	for _, name := range []string{"api/api.kama_jsonschema.go", "my-types/tag.kama_jsonschema.go"} {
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
		"schemas/tag.json": `{"type": "string", "maxLength": 3}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files:  Globs{inline(t, "schemas/*.json"), inline(t, "none/*.json")},
		OutDir: inline(t, "gen"),
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 1, "%v", r.Warnings)
	assert.ErrorIs(t, r.Warnings[0], ErrNoMatch)
	assert.ErrorContains(t, r.Warnings[0], "documents 0: "+inline(t, "none/*.json"))

	// The dir of the set is the directory both patterns begin with.
	_, err := fs.Stat(f.FS(), inline(t, "gen/schemas/tag.kama_jsonschema.go"))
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
				return "documents 0 and 1 both match " + inline(t, "s/a.json")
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
			name: "one Go file",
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
			is: ErrOptions,
			msg: func(t *testing.T) string {
				return "the documents https://x.test/a.json and https://y.test/a.json both " +
					"generate into " + inline(t, "gen/a.kama_jsonschema.go")
			},
		},
		{
			name: "one Go name in a package",
			files: map[string]string{
				"s/a.json":   `{"type": "object", "$defs": {"b": {"type": "object"}}}`,
				"s/a_b.json": `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			is:  ErrConflict,
			msg: func(*testing.T) string { return "both give the Go name AB" },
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

// TestProcRunDirectivePattern generates the files a pattern of the
// directive of a package matches into the package, a Go file for each
// schema file, whose files refer to each other by relative references. A
// document outside the pattern that a file refers to generates into the
// package too.
func TestProcRunDirectivePattern(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "//kama:option-file jsonschema=schemas/*.json\n\npackage api\n",
		"api/schemas/pet.json": `{"title": "ignored", "type": "object", "properties": {
			"tag": {"$ref": "tag.json"}, "owner": {"$ref": "../other/owner.json"}}}`,
		"api/schemas/tag.json": `{"type": "object", "properties": {"pet": {"$ref": "pet.json"}}}`,
		"api/other/owner.json": `{"type": "object", "properties": {"name": {"type": "string"}}}`,
	})

	r := runProc(t, f, ProcParamPartial{
		TypeName: und.Defined("Ignored"),
		Remotes:  und.Defined([]Remote{{Uri: "/", Dir: "."}}),
	}, gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	for file, wants := range map[string][]string{
		"api/pet.kama_jsonschema.go": {
			`schema: "` + inline(t, "api/schemas/pet.json") + `"`, "type Pet struct",
		},
		"api/tag.kama_jsonschema.go":   {"type Tag struct"},
		"api/owner.kama_jsonschema.go": {"type Owner struct"},
	} {
		got, err := fs.ReadFile(f.FS(), inline(t, file))
		assert.NilError(t, err)

		spaced := strings.Join(strings.Fields(string(got)), " ")
		for _, want := range wants {
			assert.Assert(t, strings.Contains(spaced, want), "%s: %s: %s", file, want, got)
		}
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
		{
			"jsonschema=s/**/*.json", ErrOptions,
			"matches files of the directories {dir}/s and {dir}/s/v",
		},
		{
			"jsonschema=**/*.json", ErrOptions,
			"matches files of the directories " + "{dir} and {dir}/s; one package takes the files " +
				"of one directory, so generate a tree of directories with the documents param",
		},
	} {
		f := procFs(t, map[string]string{
			"api/api.go":     "//kama:option-file " + tc.directive + "\n\npackage api\n",
			"api/s/a.json":   `{"type": "object"}`,
			"api/s/v/b.json": `{"type": "object"}`,
			"api/s/z.json":   `{"type": "object"}`,
			"api/b.json":     `{"type": "object"}`,
		})

		_, err := runProcErr(t, f, ProcParamPartial{}, gentest.Now())
		assert.ErrorIs(t, err, tc.is)
		assert.ErrorContains(t, err, strings.ReplaceAll(tc.msg, "{dir}", inline(t, "api")))
	}
}

// TestProcRunDocumentsSameName generates documents of one base name in two
// directories, each into its own package, and a document referring to both,
// whose file imports the two packages of one name under distinct names.
func TestProcRunDocumentsSameName(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go":         "package api\n",
		"s/one/v1/item.json": `{"type": "object", "properties": {"id": {"type": "integer"}}}`,
		"s/two/v1/item.json": `{"type": "object", "properties": {"name": {"type": "string"}}}`,
		"s/root.json": `{"type": "object", "properties": {
			"a": {"$ref": "one/v1/item.json"}, "b": {"$ref": "two/v1/item.json"}}}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen"),
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	got, err := fs.ReadFile(f.FS(), inline(t, "gen/root.kama_jsonschema.go"))
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(got)), " ")
	for _, want := range []string{
		`"` + thisPackage + "/" + inline(t, "gen/one/v1") + `"`,
		`v1_2 "` + thisPackage + "/" + inline(t, "gen/two/v1") + `"`,
		"A opt.Option[v1.Item]", "B opt.Option[v1_2.Item]",
	} {
		assert.Assert(t, strings.Contains(spaced, want), "%s: %s", want, got)
	}

	for _, file := range []string{
		"gen/one/v1/item.kama_jsonschema.go", "gen/two/v1/item.kama_jsonschema.go",
	} {
		got, err := fs.ReadFile(f.FS(), inline(t, file))
		assert.NilError(t, err)
		assert.Assert(t, strings.Contains(string(got), "type Item struct"), "%s", got)
	}

	validateFs(t, f, false)
}

// TestProcRunDocumentsPackageNames names the packages of the directories
// under out_dir: a directory of a package name gives that name, another
// one the name derivedName gives, and a Go file written by hand decides.
func TestProcRunDocumentsPackageNames(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go":        "package api\n",
		"s/my-types/a.json": `{"type": "object"}`,
		"s/v1.2/b.json":     `{"type": "object"}`,
		"s/hand/c.json":     `{"type": "object"}`,
		"gen/hand/doc.go":   "package custom\n",
		"s/plain/d.json":    `{"type": "object"}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen"),
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	for file, want := range map[string]string{
		"gen/my-types/a.kama_jsonschema.go": "package mytypes",
		"gen/v1.2/b.kama_jsonschema.go":     "package v12",
		"gen/hand/c.kama_jsonschema.go":     "package custom",
		"gen/plain/d.kama_jsonschema.go":    "package plain",
	} {
		got, err := fs.ReadFile(f.FS(), inline(t, file))
		assert.NilError(t, err)
		assert.Assert(t, strings.Contains(string(got), "\n"+want+"\n"), "%s: %s", file, got)
	}

	buildFs(t, f)
}

// TestProcRunDocumentsStale moves the files of a set out of a directory of
// its out_dir. The file the earlier run generated there is stale, though no
// file maps to the directory any more.
func TestProcRunDocumentsStale(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go":     "package api\n",
		"s/a.json":       `{"type": "object"}`,
		"s/v1/item.json": `{"type": "object"}`,
	})

	set := DocumentSet{
		Files:  Globs{inline(t, "s/**/*.json")},
		OutDir: inline(t, "gen"),
		Dir:    "",
		Uri:    "",
	}

	r := runProc(t, f, documentsParam(set), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	set.Files = Globs{inline(t, "s/*.json")}
	set.Uri, set.Dir = "/"+inline(t, "s")+"/", inline(t, "s")

	r = runProc(t, f, documentsParam(set), gentest.Now())
	assert.Equal(t, len(r.Warnings), 2, "%v", r.Warnings)

	for i, file := range []string{"item.kama_jsonschema.go", "zz_gen.helper.kama_jsonschema.go"} {
		assert.ErrorIs(t, r.Warnings[i], base.ErrStale)
		assert.ErrorContains(t, r.Warnings[i], inline(t, "gen/v1/"+file))
	}
}

func TestProcRunDocumentsLayoutFails(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		sets  func(t *testing.T) []DocumentSet
		msg   func(t *testing.T) string
	}{
		{
			name: "import cycle",
			files: map[string]string{
				"s/a/x.json": `{"type": "object", "properties": {"y": {"$ref": "../b/y.json"}}}`,
				"s/b/y.json": `{"type": "object", "properties": {"x": {"$ref": "../a/x.json"}}}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			msg: func(t *testing.T) string {
				return "documents refer to each other in a cycle across the directories " +
					inline(
						t,
						"gen/a",
					) + " -> " + inline(t, "gen/b") + " -> " + inline(t, "gen/a") + ": " +
					inline(
						t,
						"s/a/x.json",
					) + " #/properties/y/$ref refers to " + inline(t, "s/b/y.json") +
					", " + inline(t, "s/b/y.json") + " #/properties/x/$ref refers to " +
					inline(t, "s/a/x.json") + "; documents that refer to each other in a cycle " +
					"must share a directory"
			},
		},
		{
			name: "import cycle through a remote",
			files: map[string]string{
				"s/a/x.json": `{"type": "object", "properties": {"r": {"$ref": "https://r.test/r.json"}}}`,
				"s/b/y.json": `{"type": "object", "properties": {"x": {"$ref": "../a/x.json"}}}`,
				"r/r.json":   `{"properties": {"y": {"$ref": "https://s.test/b/y.json"}}}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{
						Files: Globs{
							inline(t, "s/**/*.json"),
						},
						OutDir: inline(t, "gen"),
						Uri:    "https://s.test/",
					},
				}
			},
			msg: func(t *testing.T) string {
				return "across the directories " + inline(
					t,
					"gen/a",
				) + " -> " + inline(
					t,
					"gen/b",
				) +
					" -> " + inline(
					t,
					"gen/a",
				) + ": https://r.test/r.json #/properties/y/$ref refers to " +
					inline(
						t,
						"s/b/y.json",
					)
			},
		},
		{
			name: "document outside the files",
			files: map[string]string{
				"s/a.json": `{"type": "object", "properties": {"b": {"$ref": "b.json"}}}`,
				"s/b.json": `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/a.json")}, OutDir: inline(t, "gen")},
				}
			},
			msg: func(t *testing.T) string {
				return "a document refers to /" + inline(t, "s/b.json") + ", the file " +
					inline(
						t,
						"s/b.json",
					) + " under the dir " + inline(t, "s") + " of documents 0, " +
					"which no pattern of its files matches; widen the files of documents 0"
			},
		},
		{
			name: "remote of two packages",
			files: map[string]string{
				"s/a/x.json": `{"type": "object", "properties": {"r": {"$ref": "https://r.test/r.json"}}}`,
				"s/b/y.json": `{"type": "object", "properties": {"r": {"$ref": "https://r.test/r.json"}}}`,
				"r/r.json":   `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			msg: func(t *testing.T) string {
				return "the documents of " + inline(t, "gen/a") + " and " + inline(t, "gen/b") +
					" refer to https://r.test/r.json, which no set of the documents param matches; " +
					"add a set of documents matching its file"
			},
		},
		{
			name: "derived name collides",
			files: map[string]string{
				"s/a-b/x.json": `{"type": "object"}`,
				"s/ab/y.json":  `{"type": "object"}`,
			},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			msg: func(t *testing.T) string {
				return `the package name "ab" derived from ` + inline(t, "gen/a-b") +
					" collides with that of " + inline(t, "gen/ab") + "; rename one of the directories"
			},
		},
		{
			name:  "derived name is a keyword",
			files: map[string]string{"s/func-/x.json": `{"type": "object"}`},
			sets: func(t *testing.T) []DocumentSet {
				return []DocumentSet{
					{Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen")},
				}
			},
			msg: func(t *testing.T) string {
				return inline(t, "gen/func-") + " gives no package name; rename the directory"
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.files["api/api.go"] = "package api\n"

			param := documentsParam(tc.sets(t)...)
			param.Remotes = und.Defined([]Remote{{Uri: "https://r.test/", Dir: inline(t, "r")}})

			_, err := runProcErr(t, procFs(t, tc.files), param, gentest.Now())
			assert.ErrorIs(t, err, ErrOptions)
			assert.ErrorContains(t, err, tc.msg(t))
		})
	}
}

func TestPackagePath(t *testing.T) {
	fsys := fstest.MapFS{
		"m/go.mod": {
			Data: []byte("// a module\nmodule \"example.com/m\" // its path\n\ngo 1.26\n"),
		},
		"m/gen/v1/a.json": {Data: []byte("{}")},
	}
	in := procIn{root: t.TempDir()}

	for dir, want := range map[string]string{
		"m": "example.com/m", "m/gen/v1": "example.com/m/gen/v1",
	} {
		got, err := packagePath(fsys, in, dir)
		assert.NilError(t, err)
		assert.Equal(t, got, want)
	}

	_, err := packagePath(fsys, in, "other/gen")
	assert.ErrorIs(t, err, ErrOptions)
	assert.ErrorContains(t, err, "no module holds other/gen")
}

// TestProcRunDocumentsForeignShapes refers to an enum, a union, a struct and
// a nullable value of another package, holds them in a union, an allOf
// product and containers, and the packages build after validate.generate.
func TestProcRunDocumentsForeignShapes(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"s/a/shapes.json": `{"type": "object", "$defs": {
			"Base": {"type": "object", "properties": {"id": {"type": "integer"}}},
			"Kind": {"type": "string", "enum": ["cat", "dog"]},
			"Pet": {"oneOf": [{"type": "string"}, {"type": "integer"}]},
			"Maybe": {"type": ["string", "null"], "minLength": 1}}}`,
		"s/b/use.json": `{"type": "object", "properties": {
			"kind": {"$ref": "../a/shapes.json#/$defs/Kind"},
			"pet": {"$ref": "../a/shapes.json#/$defs/Pet"},
			"pets": {"type": "array", "items": {"$ref": "../a/shapes.json#/$defs/Pet"}},
			"maybe": {"$ref": "../a/shapes.json#/$defs/Maybe"},
			"either": {"oneOf": [
				{"$ref": "../a/shapes.json#/$defs/Base"},
				{"$ref": "../a/shapes.json#/$defs/Kind"}]},
			"both": {"allOf": [
				{"$ref": "../a/shapes.json#/$defs/Base"},
				{"type": "object", "properties": {"name": {"type": "string"}}}]}}}`,
	})

	r := runProc(t, f, documentsParam(DocumentSet{
		Files: Globs{inline(t, "s/**/*.json")}, OutDir: inline(t, "gen"),
	}), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	validateFs(t, f, false)
}

// TestProcRunDocumentsRegenerateOne changes one file of a package after a
// full run. The validator file of the other file stays and calls
// ValidateEvaluated of a type of raw JSON text of the changed file, whose
// stub keeps the package building until validate.generate runs again.
func TestProcRunDocumentsRegenerateOne(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"s/a.json": `{"properties": {"x": {"type": "integer"}},
			"allOf": [{"$ref": "b.json#/$defs/Raw"}], "unevaluatedProperties": false}`,
		"s/b.json": `{"type": "object", "$defs": {"Raw": {"properties": {"y": true}}}}`,
	})

	set := DocumentSet{Files: Globs{inline(t, "s/*.json")}, OutDir: inline(t, "gen")}

	runProc(t, f, documentsParam(set), gentest.Now())
	validateFs(t, f, false)

	assert.NilError(t, f.Write(context.Background(), inline(t, "s/b.json"), []byte(
		`{"type": "object", "properties": {"z": {"type": "string"}},
			"$defs": {"Raw": {"properties": {"y": true}}}}`,
	)))

	runProc(t, f, documentsParam(set), gentest.Now())

	got, err := fs.ReadFile(f.FS(), inline(t, "gen/b.kama_jsonschema.kama_validate.go"))
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(got), "func (v BRaw) ValidateEvaluated("), "%s", got)

	buildFs(t, f)
}

// TestProcRunDocumentsOtherSet refers from a file of one set to a file of
// another set of another out_dir, whose type the file spells in the package
// of that set.
func TestProcRunDocumentsOtherSet(t *testing.T) {
	f := procFs(t, map[string]string{
		"api/api.go": "package api\n",
		"s1/a.json":  `{"type": "object", "properties": {"b": {"$ref": "../s2/b.json"}}}`,
		"s2/b.json":  `{"type": "object", "properties": {"n": {"type": "integer"}}}`,
	})

	r := runProc(t, f, documentsParam(
		DocumentSet{Files: Globs{inline(t, "s1/*.json")}, OutDir: inline(t, "one")},
		DocumentSet{Files: Globs{inline(t, "s2/*.json")}, OutDir: inline(t, "two")},
	), gentest.Now())
	assert.Equal(t, len(r.Warnings), 0, "%v", r.Warnings)

	got, err := fs.ReadFile(f.FS(), inline(t, "one/a.kama_jsonschema.go"))
	assert.NilError(t, err)

	spaced := strings.Join(strings.Fields(string(got)), " ")
	for _, want := range []string{
		"package one", `"` + thisPackage + "/" + inline(t, "two") + `"`, "B opt.Option[two.B]",
	} {
		assert.Assert(t, strings.Contains(spaced, want), "%s: %s", want, got)
	}

	validateFs(t, f, false)
}
