// Package shape holds a tagged enum with a variant of another package.
package shape

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"fmt"
	"io"

	"github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/circle"
	"github.com/ngicks/kama/kamaruntime/validator"
)

// Drawer draws a shape.
//
//kama:enum tagged, name="Shape", tag="type", Square="square",
//kama:enum variant("github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/circle.Circle")
type Drawer interface {
	Draw(w io.Writer, scale ...float64)
}

// Shape holds one variant of Drawer. Its JSON and XML forms carry the tag
// "type".
//
//kama:generated kama:enum
type Shape struct {
	value Drawer
}

// NewShape returns a Shape holding v.
//
//kama:generated kama:enum
func NewShape(v Drawer) Shape {
	return Shape{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Shape) Value() Drawer {
	return v.value
}

// Shape_Unknown is a Shape whose tag is missing or names no variant. Tag is the
// tag read, HasTag tells whether it was present, and Json is the JSON value
// read.
//
//kama:generated kama:enum
type Shape_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// Draw makes Shape_Unknown a Drawer. It does nothing.
//
//kama:generated kama:enum
func (Shape_Unknown) Draw(io.Writer, ...float64) {}

// Validate reports a Shape holding no variant or a Shape_Unknown, and calls the
// Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Shape) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Shape holds no variant")
	case Shape_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Shape holds an unknown variant")
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "type" as its first member. It writes the Json of a Shape_Unknown as it is.
//
//kama:generated kama:enum
func (v Shape) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case Square:
		return kamaEnumMarshalJson(enc, "type", "square", x)
	case *circle.Circle:
		return kamaEnumMarshalJson(enc, "type", "Circle", x)
	case Shape_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Shape_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Shape holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "type" names. A value whose tag
// is missing, is no string or names no variant decodes into Shape_Unknown.
//
//kama:generated kama:enum
func (v *Shape) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Shape", "type")
	if err == nil {
		switch tag {
		case "square":
			var x Square

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Shape{value: x}

			return err
		case "Circle":
			x := new(circle.Circle)

			err := json.Unmarshal(raw, x, dec.Options())
			*v = Shape{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Shape", "type", tag, has)
	}

	u := Shape_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Shape{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "type" as
// an attribute.
//
//kama:generated kama:enum
func (v Shape) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case Square:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "square"))
	case *circle.Circle:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "type", "Circle"))
	case Shape_Unknown:
		return validator.New(validator.ErrEncode, "Shape_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Shape holds no variant")
}

// UnmarshalXML decodes the variant the attribute "type" names. An element whose
// tag is missing or names no variant is skipped and decodes into Shape_Unknown.
//
//kama:generated kama:enum
func (v *Shape) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "type")
	if has {
		switch tag {
		case "square":
			var x Square

			err := d.DecodeElement(&x, &start)
			*v = Shape{value: x}

			return err
		case "Circle":
			x := new(circle.Circle)

			err := d.DecodeElement(x, &start)
			*v = Shape{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Shape", "type", tag, has)
	*v = Shape{value: Shape_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// Square is a square.
type Square struct {
	Side float64 `json:"side" xml:"side"`
}

// Draw writes the side of s, scaled.
func (s Square) Draw(w io.Writer, scale ...float64) {
	side := s.Side
	for _, f := range scale {
		side *= f
	}

	fmt.Fprintf(w, "square %g", side)
}
