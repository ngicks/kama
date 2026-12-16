---
description: "Code generators render Go source through genhelper"
applyTo: ""
---

### Generators render through genhelper

A code generator in this repository renders Go source through `github.com/ngicks/kama/kamalib/pkg/genhelper`.
It does not assemble Go source with `fmt.Sprintf`, `strings.Builder` or string concatenation.

#### Rules

- Render every declaration, statement and expression of generated code as genhelper steps.
  - Use `Func` and `DocFunc` for a function, and `Switch`, `If`, `For` and `ForRange` for a statement.
  - Use `Stmt`, `Line` and `Expr` for a line or a piece of text. The format string holds the text the author writes. Generated text goes in as an argument.
  - Use `Join` for a separated list and `Comment` for a doc comment.
- Take every parameter and local of generated code from the `Scope` by role.
  - Declare it with `genhelper.Decl` and read it with `genhelper.Ref` or `genhelper.Use`.
  - Do not write the name of a local into a format string, as in `"func (v %s) Value()"`.
- Build the context with `genhelper.NewBaseContext`. It links the scope with the imports of the destination file.
  - Reserve the package-level names of the destination package in the scope.
- Spell a package qualifier with `Package.Qual` and a type with `Package.Type`.
  - Take the identifier of an import from the `Package` of the context. Do not pick one by hand.
  - Do not spell a type of generated code with `types.TypeString` and a qualifier of your own.
- Wrap a doc comment with `genhelper.WrapComment` and print it with `Comment`. Do not write a wrapping routine in the generator.
  - A small `doc` helper over them is fine.
- Apply these rules to a generator that edits a hand-written file in place. `genhelper.Render` returns text, and the generator inserts that text.
  - Do not format the rendered text in the generator. The output formats a file when it stages the file.
  - A hand-written file may belong to the formatter of its project. A `base.Whole` carries a mark that makes the output skip its formatter for that file.

#### When plain text is allowed

- A message for a person is plain text, such as an error or a warning of the generator.
- A fixed function that depends on nothing but the identifiers of its imports may be a source template. Give the reason in a comment on the template.
- A name derived from the source is plain text, such as `"Is" + typeName`. The step that declares it still renders through genhelper.
- The sentence of a doc comment is plain text. It may come from `fmt.Sprintf`. A name of a local in it comes from the scope.
- Source text copied from the input is plain text, such as the parameter types of a method. `Package.Type` prints a variadic parameter as a slice.

#### Why

- A hard-coded local shadows an import of the same name inside the function body. A file that imports the validator package as `v` breaks `func (v Pet) Validate() error { return v.New(...) }`.
- The scope hands out names. Steps written apart from each other neither duplicate nor shadow a name.
- An import added late avoids the names of locals, and a local avoids the names of imports.
- A step states structure. A reader sees a `switch` as `Switch`, not as `"\tswitch x := v.value.(type) {\n"`.
- All generators share one vocabulary. A fix in genhelper reaches every generator.

#### Shape

Render a function as steps over a scope:

```go
var l genhelper.Lang[genhelper.BaseContext]

c := genhelper.NewBaseContext(
	genhelper.NewScope(),
	&genhelper.Package{Imports: imports, Path: pkg.PkgPath},
)

src, err := l.Render(
	c,
	l.Func(
		l.Expr("func (%s %s) Value() %s", genhelper.Decl("v"), wrapper, iface),
		l.Stmt("return %s.value", genhelper.Ref("v")),
	),
)
```

Do not format the function by hand:

```go
src := fmt.Sprintf("func (v %s) Value() %s {\n\treturn v.value\n}", wrapper, iface)
```
