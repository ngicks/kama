package enum

import (
	"fmt"
	"path"
	"strings"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/pkg/genhelper"
	"github.com/ngicks/kama/kamalib/pkg/importdecl"
)

// bytesPath is the import path the shared functions use besides
// taggedImports.
const bytesPath = "bytes"

// helperFile returns the shared file of pkg in dir, holding the functions
// the methods of its tagged enums call.
func helperFile(pkg *packages.Package, dir string) (base.Output, error) {
	p := importdecl.NewParser(pkg.Types)
	p.Reserve(pkg.Types.Scope().Names()...)

	// The names are valid identifiers, which is all Require checks.
	_ = p.Require(append([]importdecl.Import{
		{Package: importdecl.Package{Path: bytesPath, Name: "bytes"}},
	}, taggedImports...)...)

	m, _ := p.ParseAst(nil)

	c := genhelper.NewBaseContext(
		genhelper.NewScope(),
		&genhelper.Package{Imports: m, Path: pkg.PkgPath},
	)

	jt, v, x := ident(jsontextPath), ident(validatorPath), ident(xmlPath)
	render := func(fn genExpr) (base.Part, error) {
		text, err := fn(c)
		return base.Decl(text), err
	}

	parts, err := opiter.TryCollect(
		opiter.SlicesValues([]genExpr{
			lang.Expr(jsonTagSrc, jt, v, ident(bytesPath)),
			lang.Expr(unknownTagSrc, v),
			lang.Expr(marshalJsonSrc, jt, v, ident(bytesPath), ident(jsonPath)),
			lang.Expr(kindNameSrc, jt),
			lang.Expr(xmlTagSrc, x),
			lang.Expr(xmlStartSrc, x),
		}).
			Disassemble(render),
	)
	if err != nil {
		return nil, fmt.Errorf("enum: %s: %w", pkg.PkgPath, err)
	}

	return base.Composed{
		Path:    path.Join(dir, naming.SharedFile(helperKind)),
		Package: pkg.Name,
		Imports: m,
		Parts:   parts,
	}, nil
}

// ident spells the identifier the file accesses the package at pkgPath
// through. The shared functions spell the members after it themselves.
func ident(pkgPath string) genExpr {
	return func(c genCtx) (string, error) {
		s, err := c.Package().Qual(pkgPath, "X")
		return strings.TrimSuffix(s, ".X"), err
	}
}

// The shared functions, as formats taking the identifiers of their
// imports.
//
// The functions depend on nothing but those identifiers, so they stay
// source templates. Their locals keep fixed names. The file holds nothing
// but the functions and their imports. An import is accessed through the
// name of its package or that name with a suffix such as _2, which no
// local takes.
const (
	jsonTagSrc = `// kamaEnumJsonTag returns the string value of the member tag of raw, a
// value of typeName decoded with opts, and whether raw has the member. A
// raw value that is no object, or a member that is no string, is an error.
func kamaEnumJsonTag(
	opts %[1]s.Options,
	raw %[1]s.Value,
	typeName, tag string,
) (string, bool, error) {
	if raw.Kind() != '{' {
		return "", false, %[2]s.New(
			%[2]s.ErrOneOf, "%%s: want a JSON object, got %%s",
			typeName, kamaEnumKindName(raw.Kind()),
		)
	}

	dec := %[1]s.NewDecoder(%[3]s.NewReader(raw), opts)
	if _, err := dec.ReadToken(); err != nil {
		return "", false, err
	}

	for dec.PeekKind() == '"' {
		name, err := dec.ReadToken()
		if err != nil {
			return "", false, err
		}

		if name.String() != tag {
			if err := dec.SkipValue(); err != nil {
				return "", false, err
			}

			continue
		}

		if k := dec.PeekKind(); k != '"' {
			return "", true, %[2]s.New(
				%[2]s.ErrOneOf, "%%s: the tag %%q is a JSON %%s, not a string",
				typeName, tag, kamaEnumKindName(k),
			)
		}

		value, err := dec.ReadToken()
		if err != nil {
			return "", true, err
		}

		return value.String(), true, nil
	}

	return "", false, nil
}`

	unknownTagSrc = `// kamaEnumUnknownTag returns the error of a value of typeName whose tag
// is missing or holds value, which names no variant.
func kamaEnumUnknownTag(typeName, tag, value string, has bool) error {
	if !has {
		return %[1]s.New(%[1]s.ErrOneOf, "%%s: the tag %%q is missing", typeName, tag)
	}

	// The value comes from the input, so it is cut short.
	return %[1]s.New(
		%[1]s.ErrOneOf, "%%s: the tag %%q names no variant: %%.40q", typeName, tag, value,
	)
}`

	marshalJsonSrc = `// kamaEnumMarshalJson writes v, a variant, as a JSON object whose first
// member is the tag holding value. A member of v named tag is dropped,
// since an object holds a name once.
func kamaEnumMarshalJson(enc *%[1]s.Encoder, tag, value string, v any) error {
	raw, err := %[4]s.Marshal(v, enc.Options())
	if err != nil {
		return err
	}

	if k := %[1]s.Value(raw).Kind(); k != '{' {
		return %[2]s.New(
			%[2]s.ErrEncode, "%%T encodes to a JSON %%s, not an object", v, kamaEnumKindName(k),
		)
	}

	dec := %[1]s.NewDecoder(%[3]s.NewReader(raw), enc.Options())
	if _, err := dec.ReadToken(); err != nil {
		return err
	}

	for _, tok := range []%[1]s.Token{
		%[1]s.BeginObject, %[1]s.String(tag), %[1]s.String(value),
	} {
		if err := enc.WriteToken(tok); err != nil {
			return err
		}
	}

	for dec.PeekKind() == '"' {
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}

		// The next read voids tok.
		name := tok.String()

		member, err := dec.ReadValue()
		if err != nil {
			return err
		}

		if name == tag {
			continue
		}

		if err := enc.WriteToken(%[1]s.String(name)); err != nil {
			return err
		}

		if err := enc.WriteValue(member); err != nil {
			return err
		}
	}

	return enc.WriteToken(%[1]s.EndObject)
}`

	kindNameSrc = `// kamaEnumKindName names the JSON kind k for messages.
func kamaEnumKindName(k %[1]s.Kind) string {
	switch k {
	case '{':
		return "object"
	case '[':
		return "array"
	}

	return k.String()
}`

	xmlTagSrc = `// kamaEnumXmlTag returns the value of the attribute tag of start, and
// whether start has it.
func kamaEnumXmlTag(start %[1]s.StartElement, tag string) (string, bool) {
	for _, a := range start.Attr {
		if a.Name.Local == tag {
			return a.Value, true
		}
	}

	return "", false
}`

	xmlStartSrc = `// kamaEnumXmlStart returns start with the attribute tag holding value as
// its first attribute, in place of any attribute of that name.
func kamaEnumXmlStart(start %[1]s.StartElement, tag, value string) %[1]s.StartElement {
	attrs := []%[1]s.Attr{{Name: %[1]s.Name{Local: tag}, Value: value}}
	for _, a := range start.Attr {
		if a.Name.Local != tag {
			attrs = append(attrs, a)
		}
	}

	start.Attr = attrs

	return start
}`
)
