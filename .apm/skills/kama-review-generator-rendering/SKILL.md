---
name: kama-review-generator-rendering
description: "Use this to review a change to a code generator under kamalib/generator. It finds generated Go source that is assembled with fmt.Sprintf, strings.Builder or string concatenation and bypasses genhelper."
---

# Review: generators render through genhelper

A code generator in this repository renders Go source through `kamalib/pkg/genhelper`.
This review finds code that assembles Go source by hand.
Report findings. Do not edit files unless the caller asks for fixes.

## Scope

- Review every non-test Go file under `kamalib/generator/<name>` that the change touches.
- Review a whole generator when the change adds it.
- Skip `internal/fixture`, `testdata` and files that carry a `Code generated` header.

## Step 1: find the candidates

Run these searches from the `kamalib` module root. Replace `<dir>` with the directory of the generator.

```sh
# Prints nothing when no file of the generator imports genhelper.
grep -rl --include='*.go' --exclude='*_test.go' 'pkg/genhelper' <dir>

# Go source in string literals: keywords, braces and escaped layout.
grep -rnE --include='*.go' --exclude='*_test.go' \
  '"[^"]*(func |type |const \(|var |switch |case |return |if |for |:= )[^"]*"' <dir>
grep -rnE --include='*.go' --exclude='*_test.go' '\\n\\t|\{\\n|\\n\}' <dir>

# Raw string literals, which hold source templates.
grep -rnE --include='*.go' --exclude='*_test.go' '(=|\() *`' <dir>

# Text builders and formatters that may hold Go source.
grep -rnE --include='*.go' --exclude='*_test.go' \
  'strings\.Builder|bytes\.Buffer|fmt\.Fprintf|fmt\.Sprintf|strings\.Join|WriteString' <dir>

# Types and qualifiers spelled without Package.
grep -rnE --include='*.go' --exclude='*_test.go' \
  'types\.TypeString|\.Qualifier\(|\.Ident\(' <dir>
```

A match is a candidate. Read each match before reporting it.

## Step 2: judge each candidate

Report a candidate when one of these holds:

- A format string or a string literal holds Go source: a declaration, a statement or an expression of generated code.
- A format string holds the name of a parameter or a local of generated code, such as `v`, `x`, `err`, `dec` or `enc`.
  - Check whether an import of the destination file can take that name and whether the body uses that import. Name the collision in the finding.
  - A parameter that shares its name with an import only in the signature compiles. The body is where the local shadows the import.
- An identifier of an import is picked by hand and does not come from the `Package` of the context.
- `types.TypeString` or a qualifier of the generator spells a type of generated code.
- The generator wraps a doc comment with a routine of its own and skips `genhelper.WrapComment`.
- A generator that edits a file in place skips genhelper for the text it inserts.

Do not report these:

- A message for a person, such as an error, a warning or a log line.
- A name derived from the source, such as `"Is" + typeName` or `prefix + v.name`.
- A format string passed to `genhelper.Expr`, `genhelper.Stmt` or the methods of `genhelper.Lang`.
- A fixed source template whose comment gives the reason it stays plain text.
- The sentence of a doc comment built with `fmt.Sprintf`.
- Source text copied from the input, such as the parameter types of a method.
- A directive, a marker or a file name.

## Step 3: check the genhelper code that exists

- Does the context come from `genhelper.NewBaseContext`, with the import map of the destination file in its `Package`?
- Does the scope reserve the package-level names of the destination package?
- Does every parameter and local come from `genhelper.Decl`, `genhelper.Ref` or `genhelper.Use`?
- Do `Package.Qual` and `Package.Type` spell every qualifier and type?
- Does a test generate into a file whose import takes the name of a local, and compile the result?

## Report

List the findings, the most severe first. Give each finding:

- `file:line` of the code that builds the text.
- The text it builds, shortened.
- The rule it breaks.
- The genhelper step that replaces it, such as `Func`, `Switch`, `Stmt` or `Package.Qual`.

State plainly when the review finds nothing.
