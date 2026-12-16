package enum

import (
	"go/types"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/genhelper"
)

func (r renderer) marshalJson() genStep {
	unknown := unknownName(r.dir)
	marshalCase := func(t types.Type, tag string) genCase {
		return lang.Case(typ(t), lang.Stmt(
			"return kamaEnumMarshalJson(%s, %q, %q, %s)",
			genhelper.Ref("enc"), r.dir.tag, tag, genhelper.Ref("x"),
		))
	}

	cases := opiter.WrapSeq2(r.variants()).
		Assemble(marshalCase).
		Concat(opiter.Once(lang.Case(lang.Expr("%s", unknown), lang.Steps(
			lang.If(
				lang.Expr("%s.Json == nil", genhelper.Ref("x")),
				lang.Stmt("return %s", validatorError("ErrEncode", unknown+" holds no JSON value")),
				nil,
			),
			emptyLine,
			lang.Stmt("return %s.WriteValue(%s.Json)", genhelper.Ref("enc"), genhelper.Ref("x")),
		)))).
		CollectSlice()

	return lang.DocFunc(
		doc(
			"MarshalJSONTo writes the JSON object of the variant %s holds with the tag %q as "+
				"its first member. It writes the Json of a %s as it is.",
			genhelper.Ref("v"), r.dir.tag, unknown,
		),
		lang.Expr(
			"func (%s %s) MarshalJSONTo(%s *%s) error",
			genhelper.Decl("v"), r.dir.name, genhelper.Decl("enc"), qual(jsontextPath, "Encoder"),
		),
		r.typeSwitch(cases),
		emptyLine,
		lang.Stmt("return %s", r.noVariant()),
	)
}

func (r renderer) unmarshalJson() genStep {
	unmarshal := func(target genExpr) genExpr {
		return lang.Expr(
			"%s(%s, %s, %s.Options())",
			qual(jsonPath, "Unmarshal"), genhelper.Ref("raw"), target, genhelper.Ref("dec"),
		)
	}

	cases := opiter.WrapSeq2(r.variants()).
		Assemble(func(t types.Type, tag string) genCase { return r.decodeCase(t, tag, unmarshal) }).
		CollectSlice()

	return lang.DocFunc(
		doc(
			"UnmarshalJSONFrom decodes the variant the tag %q names. A value whose tag is "+
				"missing, is no string or names no variant decodes into %s.",
			r.dir.tag, unknownName(r.dir),
		),
		lang.Expr(
			"func (%s *%s) UnmarshalJSONFrom(%s *%s) error",
			genhelper.Decl("v"), r.dir.name, genhelper.Decl("dec"), qual(jsontextPath, "Decoder"),
		),
		lang.Stmt(
			"%s, %s := %s.ReadValue()",
			genhelper.Decl("raw"), genhelper.Decl("err"), genhelper.Ref("dec"),
		),
		lang.If(
			lang.Expr("%s != nil", genhelper.Ref("err")),
			lang.Stmt("return %s", genhelper.Ref("err")),
			nil,
		),
		emptyLine,
		lang.Stmt(
			"%s, %s, %s := kamaEnumJsonTag(%s.Options(), %s, %q, %q)",
			genhelper.Decl("tag"), genhelper.Decl("has"), genhelper.Ref("err"),
			genhelper.Ref("dec"), genhelper.Ref("raw"), r.dir.name, r.dir.tag,
		),
		lang.If(lang.Expr("%s == nil", genhelper.Ref("err")), lang.Steps(
			lang.Switch(lang.Name("tag"), cases...),
			emptyLine,
			lang.Stmt(
				"%s = kamaEnumUnknownTag(%q, %q, %s, %s)",
				genhelper.Ref(
					"err",
				),
				r.dir.name,
				r.dir.tag,
				genhelper.Ref("tag"),
				genhelper.Ref("has"),
			),
		), nil),
		emptyLine,
		lang.Stmt(
			"%s := %s{Tag: %s, HasTag: %s, Json: %s.Clone(), err: %s}",
			genhelper.Decl("u"), unknownName(r.dir), genhelper.Ref("tag"), genhelper.Ref("has"),
			genhelper.Ref("raw"), genhelper.Ref("err"),
		),
		lang.Stmt("*%s = %s{value: %s}", genhelper.Ref("v"), r.dir.name, genhelper.Ref("u")),
		emptyLine,
		lang.Stmt("return nil"),
	)
}

func (r renderer) marshalXml() genStep {
	unknown := unknownName(r.dir)
	encodeCase := func(t types.Type, tag string) genCase {
		return lang.Case(typ(t), lang.Stmt(
			"return %s.EncodeElement(%s, kamaEnumXmlStart(%s, %q, %q))",
			genhelper.Ref("e"), genhelper.Ref("x"), genhelper.Ref("start"), r.dir.tag, tag,
		))
	}

	cases := opiter.WrapSeq2(r.variants()).
		Assemble(encodeCase).
		Concat(opiter.Once(lang.Case(
			lang.Expr("%s", unknown),
			lang.Stmt("return %s", validatorError("ErrEncode", unknown+" has no XML form")),
		))).
		CollectSlice()

	return lang.DocFunc(
		doc(
			"MarshalXML writes the element of the variant %s holds with the tag %q as an "+
				"attribute.",
			genhelper.Ref("v"), r.dir.tag,
		),
		lang.Expr(
			"func (%s %s) MarshalXML(%s *%s, %s %s) error",
			genhelper.Decl("v"), r.dir.name,
			genhelper.Decl("e"), qual(xmlPath, "Encoder"),
			genhelper.Decl("start"), qual(xmlPath, "StartElement"),
		),
		r.typeSwitch(cases),
		emptyLine,
		lang.Stmt("return %s", r.noVariant()),
	)
}

func (r renderer) unmarshalXml() genStep {
	decodeElement := func(target genExpr) genExpr {
		return lang.Expr(
			"%s.DecodeElement(%s, &%s)", genhelper.Ref("d"), target, genhelper.Ref("start"),
		)
	}

	cases := opiter.WrapSeq2(r.variants()).
		Assemble(func(t types.Type, tag string) genCase { return r.decodeCase(t, tag, decodeElement) }).
		CollectSlice()

	// The cases declare an err of their own and render before the err of
	// the function. Claiming the name for the function first keeps it from
	// taking another, since a name a nested scope holds counts as taken.
	claimErr := lang.Append(func(c genCtx) (string, error) {
		c.Scope().Use("err")
		return "", nil
	})

	return lang.DocFunc(
		doc(
			"UnmarshalXML decodes the variant the attribute %q names. An element whose tag is "+
				"missing or names no variant is skipped and decodes into %s.",
			r.dir.tag, unknownName(r.dir),
		),
		lang.Expr(
			"func (%s *%s) UnmarshalXML(%s *%s, %s %s) error",
			genhelper.Decl("v"), r.dir.name,
			genhelper.Decl("d"), qual(xmlPath, "Decoder"),
			genhelper.Decl("start"), qual(xmlPath, "StartElement"),
		),
		claimErr,
		lang.Stmt(
			"%s, %s := kamaEnumXmlTag(%s, %q)",
			genhelper.Decl("tag"), genhelper.Decl("has"), genhelper.Ref("start"), r.dir.tag,
		),
		lang.If(
			lang.Name("has"),
			lang.Switch(lang.Name("tag"), cases...),
			nil,
		),
		emptyLine,
		lang.Stmt(
			"%s := kamaEnumUnknownTag(%q, %q, %s, %s)",
			genhelper.Decl(
				"err",
			),
			r.dir.name,
			r.dir.tag,
			genhelper.Ref("tag"),
			genhelper.Ref("has"),
		),
		lang.Stmt(
			"*%s = %s{value: %s{Tag: %s, HasTag: %s, err: %s}}",
			genhelper.Ref("v"), r.dir.name, unknownName(r.dir),
			genhelper.Ref("tag"), genhelper.Ref("has"), genhelper.Ref("err"),
		),
		emptyLine,
		lang.Stmt("return %s.Skip()", genhelper.Ref("d")),
	)
}

// decodeCase returns the case of the tag value tag decoding into a
// variant of type t. call spells the call decoding into the pointer
// target. The variant goes into the wrapper before the error of call
// returns, so that a caller reads what was decoded.
//
// The err of the case shadows any err of the function on purpose: the
// case returns its own.
func (r renderer) decodeCase(t types.Type, tag string, call func(target genExpr) genExpr) genCase {
	declare := lang.Stmt("var %s %s", genhelper.Decl("x"), typ(t))
	target := lang.Expr("&%s", genhelper.Ref("x"))

	if p, ok := t.(*types.Pointer); ok {
		declare = lang.Stmt("%s := new(%s)", genhelper.Decl("x"), typ(p.Elem()))
		target = lang.Name("x")
	}

	return lang.Case(lang.Expr("%q", tag), lang.Steps(
		declare,
		emptyLine,
		lang.Stmt("%s := %s", genhelper.Shadow("err"), call(target)),
		lang.Stmt("*%s = %s{value: %s}", genhelper.Ref("v"), r.dir.name, genhelper.Ref("x")),
		emptyLine,
		lang.Stmt("return %s", genhelper.Ref("err")),
	))
}
