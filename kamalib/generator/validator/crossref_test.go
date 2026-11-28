package validator

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// rawFile returns a file of the package pkg declaring the raw JSON text
// type name under directive.
func rawFile(pkg, directive, name string) string {
	return "package " + pkg + "\n\nimport \"encoding/json/jsontext\"\n\n" +
		directive + "\ntype " + name + " jsontext.Value\n\n" +
		"func (v " + name + ") RawJson() jsontext.Value { return jsontext.Value(v) }\n"
}

func TestRefQualifiedErrors(t *testing.T) {
	cases := []struct {
		name string
		rule string
		want string
	}{
		{"not loaded", `ref("example.com/nope.T")`, `package "example.com/nope" is not loaded`},
		{"unexported", `ref("{b}.hidden")`, "b.hidden is unexported"},
		{"missing", `decode("{b}.Missing")`, "declares no type Missing"},
		{"no name", `ref("{b}.")`, "is no type name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := modulePath(t) + "/b"
			rule := strings.ReplaceAll(tc.rule, "{b}", b)

			_, err := generate(t, map[string]string{
				"a/a.go": rawFile("a", "//kama:validate "+rule, "A"),
				"b/b.go": rawFile("b", "//kama:validate kind(\"object\")", "B"),
			}, testRun{})
			assert.ErrorContains(t, err, tc.want)
			assert.ErrorContains(
				t,
				err,
				"//kama:validate "+rule[:strings.Index(rule, "(")]+" on type A",
			)
		})
	}
}

// TestRefQualifiedOwnPackage names a type of the generated package by its
// import path, which spells it unqualified.
func TestRefQualifiedOwnPackage(t *testing.T) {
	a := modulePath(t) + "/a"
	src := validateOf(t, map[string]string{
		"a/a.go": rawFile("a", `//kama:validate props(field("n", ref("`+a+`.A")))`, "A"),
	}, "a.kama_validate.go", "A")

	assertContains(t, src, "return A(m).Validate(stopOnFirstError)")
}

// TestRefQualifiedDependency names a type of a package the run loads as a
// dependency of the generated package only.
func TestRefQualifiedDependency(t *testing.T) {
	b := modulePath(t) + "/b"
	out, err := generateLoading(t, map[string]string{
		"a/a.go": strings.Replace(
			rawFile("a", `//kama:validate props(field("n", ref("`+b+`.B")))`, "A"),
			`import "encoding/json/jsontext"`,
			"import (\n\t\"encoding/json/jsontext\"\n\n\t\""+b+"\"\n)\n\nvar _ = b.B(nil)",
			1,
		),
		"b/b.go": rawFile("b", "", "B") +
			"\nfunc (v B) Validate(bool) error { return nil }\n",
	}, "a")
	assert.NilError(t, err)

	assertContains(t, out["a.kama_validate.go"], "return b.B(m).Validate(stopOnFirstError)")
}
