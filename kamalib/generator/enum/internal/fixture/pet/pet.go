// Package pet holds a tagged enum whose interface has an unexported
// method.
package pet

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"errors"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// petKind is a kind of pet.
//
//kama:enum tagged, name=Pet, tag="kind",
//kama:enum Cat="cat", Dog="dog", Fish
type petKind interface {
	isPet()
}

// Pet holds one variant of petKind. Its JSON and XML forms carry the tag
// "kind".
//
//kama:generated kama:enum
type Pet struct {
	value petKind
}

// NewPet returns a Pet holding v.
//
//kama:generated kama:enum
func NewPet(v petKind) Pet {
	return Pet{value: v}
}

// Value returns the variant v holds, or nil.
//
//kama:generated kama:enum
func (v Pet) Value() petKind {
	return v.value
}

// Pet_Unknown is a Pet whose tag is missing or names no variant. Tag is the tag
// read, HasTag tells whether it was present, and Json is the JSON value read.
//
//kama:generated kama:enum
type Pet_Unknown struct {
	Tag    string
	HasTag bool
	Json   jsontext.Value
	err    error
}

// isPet makes Pet_Unknown a petKind. It does nothing.
//
//kama:generated kama:enum
func (Pet_Unknown) isPet() {}

// Validate reports a Pet holding no variant or a Pet_Unknown, and calls the
// Validate method of the variant v holds where it has one.
//
//kama:generated kama:enum
func (v Pet) Validate(stopOnFirstError bool) error {
	switch x := v.value.(type) {
	case nil:
		return validator.New(validator.ErrNil, "Pet holds no variant")
	case Pet_Unknown:
		if x.err != nil {
			return x.err
		}

		return validator.New(validator.ErrOneOf, "Pet holds an unknown variant")
	case Cat:
		return x.Validate(stopOnFirstError)
	}

	return nil
}

// MarshalJSONTo writes the JSON object of the variant v holds with the tag
// "kind" as its first member. It writes the Json of a Pet_Unknown as it is.
//
//kama:generated kama:enum
func (v Pet) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch x := v.value.(type) {
	case Cat:
		return kamaEnumMarshalJson(enc, "kind", "cat", x)
	case *Dog:
		return kamaEnumMarshalJson(enc, "kind", "dog", x)
	case Fish:
		return kamaEnumMarshalJson(enc, "kind", "Fish", x)
	case Pet_Unknown:
		if x.Json == nil {
			return validator.New(validator.ErrEncode, "Pet_Unknown holds no JSON value")
		}

		return enc.WriteValue(x.Json)
	}

	return validator.New(validator.ErrNil, "Pet holds no variant")
}

// UnmarshalJSONFrom decodes the variant the tag "kind" names. A value whose tag
// is missing, is no string or names no variant decodes into Pet_Unknown.
//
//kama:generated kama:enum
func (v *Pet) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}

	tag, has, err := kamaEnumJsonTag(dec.Options(), raw, "Pet", "kind")
	if err == nil {
		switch tag {
		case "cat":
			var x Cat

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Pet{value: x}

			return err
		case "dog":
			x := new(Dog)

			err := json.Unmarshal(raw, x, dec.Options())
			*v = Pet{value: x}

			return err
		case "Fish":
			var x Fish

			err := json.Unmarshal(raw, &x, dec.Options())
			*v = Pet{value: x}

			return err
		}

		err = kamaEnumUnknownTag("Pet", "kind", tag, has)
	}

	u := Pet_Unknown{Tag: tag, HasTag: has, Json: raw.Clone(), err: err}
	*v = Pet{value: u}

	return nil
}

// MarshalXML writes the element of the variant v holds with the tag "kind" as
// an attribute.
//
//kama:generated kama:enum
func (v Pet) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	switch x := v.value.(type) {
	case Cat:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "kind", "cat"))
	case *Dog:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "kind", "dog"))
	case Fish:
		return e.EncodeElement(x, kamaEnumXmlStart(start, "kind", "Fish"))
	case Pet_Unknown:
		return validator.New(validator.ErrEncode, "Pet_Unknown has no XML form")
	}

	return validator.New(validator.ErrNil, "Pet holds no variant")
}

// UnmarshalXML decodes the variant the attribute "kind" names. An element whose
// tag is missing or names no variant is skipped and decodes into Pet_Unknown.
//
//kama:generated kama:enum
func (v *Pet) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	tag, has := kamaEnumXmlTag(start, "kind")
	if has {
		switch tag {
		case "cat":
			var x Cat

			err := d.DecodeElement(&x, &start)
			*v = Pet{value: x}

			return err
		case "dog":
			x := new(Dog)

			err := d.DecodeElement(x, &start)
			*v = Pet{value: x}

			return err
		case "Fish":
			var x Fish

			err := d.DecodeElement(&x, &start)
			*v = Pet{value: x}

			return err
		}
	}

	err := kamaEnumUnknownTag("Pet", "kind", tag, has)
	*v = Pet{value: Pet_Unknown{Tag: tag, HasTag: has, err: err}}

	return d.Skip()
}

// Cat is a cat. Its Validate method takes a pointer.
type Cat struct {
	Name  string `json:"name"  xml:"name"`
	Lives int    `json:"lives" xml:"lives"`
}

func (Cat) isPet() {}

// ErrNoLives is the error of a cat without lives.
var ErrNoLives = errors.New("pet: the cat has no lives")

// Validate reports a cat without lives.
func (c *Cat) Validate(bool) error {
	if c.Lives <= 0 {
		return ErrNoLives
	}

	return nil
}

// Dog is a dog. Only a pointer to a Dog is a petKind. Its member kind is
// named like the tag of Pet.
type Dog struct {
	Kind string `json:"kind" xml:"breed"`
	Good bool   `json:"good" xml:"good"`
}

func (*Dog) isPet() {}

// Fish is a fish. Its tag value is its name.
type Fish struct {
	Fins int `json:"fins" xml:"fins"`
}

func (Fish) isPet() {}
