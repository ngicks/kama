package tests

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/circle"
	"github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/pet"
	"github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/shape"
	"github.com/ngicks/kama/kamaruntime/validator"
)

func TestJsonRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name string
		pet  pet.Pet
		json string
		// want is the variant decoded, the one of pet when nil.
		want any
	}{
		{
			name: "value variant",
			pet:  pet.NewPet(pet.Cat{Name: "tama", Lives: 9}),
			json: `{"kind":"cat","name":"tama","lives":9}`,
		},
		{
			name: "pointer variant",
			pet:  pet.NewPet(&pet.Dog{Good: true}),
			json: `{"kind":"dog","good":true}`,
			want: &pet.Dog{Kind: "dog", Good: true},
		},
		{
			name: "tag value of the type name",
			pet:  pet.NewPet(pet.Fish{Fins: 3}),
			json: `{"kind":"Fish","fins":3}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.pet)
			assert.NilError(t, err)
			assert.Equal(t, string(b), tc.json)

			want := tc.want
			if want == nil {
				want = tc.pet.Value()
			}

			var got pet.Pet
			assert.NilError(t, json.Unmarshal(b, &got))
			assert.DeepEqual(t, got.Value(), want)
		})
	}
}

func TestJsonMemberNamedLikeTag(t *testing.T) {
	b, err := json.Marshal(pet.NewPet(&pet.Dog{Kind: "shiba", Good: true}))
	assert.NilError(t, err)
	assert.Equal(t, string(b), `{"kind":"dog","good":true}`)

	// The tag decodes into the member of the variant named like it.
	var got pet.Pet
	assert.NilError(t, json.Unmarshal([]byte(`{"good":false,"kind":"dog"}`), &got))
	assert.DeepEqual(t, got.Value(), &pet.Dog{Kind: "dog"})
}

func TestJsonUnknown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		json    string
		unknown pet.Pet_Unknown
		msg     string
	}{
		{
			name:    "unknown tag",
			json:    `{"kind":"bird","wings":2}`,
			unknown: pet.Pet_Unknown{Tag: "bird", HasTag: true},
			msg:     `Pet: the tag "kind" names no variant: "bird"`,
		},
		{
			name:    "missing tag",
			json:    `{"wings":2}`,
			unknown: pet.Pet_Unknown{},
			msg:     `Pet: the tag "kind" is missing`,
		},
		{
			name:    "tag of no string",
			json:    `{"kind":1}`,
			unknown: pet.Pet_Unknown{HasTag: true},
			msg:     `Pet: the tag "kind" is a JSON number, not a string`,
		},
		{
			name:    "no object",
			json:    `[1]`,
			unknown: pet.Pet_Unknown{},
			msg:     "Pet: want a JSON object, got array",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got pet.Pet
			assert.NilError(t, json.Unmarshal([]byte(tc.json), &got))

			u, ok := got.Value().(pet.Pet_Unknown)
			assert.Assert(t, ok, "%T", got.Value())
			assert.Equal(t, u.Tag, tc.unknown.Tag)
			assert.Equal(t, u.HasTag, tc.unknown.HasTag)
			assert.Equal(t, string(u.Json), tc.json)

			err := got.Validate(false)
			assert.ErrorIs(t, err, validator.ErrOneOf)
			assert.ErrorContains(t, err, tc.msg)

			// The raw value is written back as it is.
			b, err := json.Marshal(got)
			assert.NilError(t, err)
			assert.Equal(t, string(b), tc.json)
		})
	}
}

func TestJsonVariantError(t *testing.T) {
	var got pet.Pet

	err := json.Unmarshal([]byte(`{"kind":"cat","lives":"many"}`), &got)
	assert.ErrorContains(t, err, "lives")

	_, ok := got.Value().(pet.Cat)
	assert.Assert(t, ok, "the variant goes in beside the error: %T", got.Value())
}

func TestJsonMalformed(t *testing.T) {
	var got pet.Pet

	err := json.Unmarshal([]byte(`{"kind":"cat"`), &got)
	assert.Assert(t, err != nil)
}

func TestJsonOptionsReachVariant(t *testing.T) {
	var calls int

	opts := json.JoinOptions(
		json.WithUnmarshalers(json.UnmarshalFunc(func(b []byte, v *int) error {
			calls++
			*v = 7

			return nil
		})),
		json.WithMarshalers(json.MarshalFunc(func(v int) ([]byte, error) {
			calls++
			return []byte(`"int"`), nil
		})),
	)

	var got pet.Pet
	assert.NilError(t, json.Unmarshal([]byte(`{"kind":"cat","lives":1}`), &got, opts))
	assert.DeepEqual(t, got.Value(), pet.Cat{Lives: 7})

	b, err := json.Marshal(got, opts)
	assert.NilError(t, err)
	assert.Equal(t, string(b), `{"kind":"cat","name":"","lives":"int"}`)
	assert.Equal(t, calls, 2)
}

func TestJsonEncoderOptions(t *testing.T) {
	b, err := json.Marshal(pet.NewPet(pet.Fish{Fins: 1}), jsontext.Multiline(true))
	assert.NilError(t, err)

	var got pet.Pet
	assert.NilError(t, json.Unmarshal(b, &got))
	assert.DeepEqual(t, got.Value(), pet.Fish{Fins: 1})
}

func TestValidate(t *testing.T) {
	assert.NilError(t, pet.NewPet(pet.Cat{Lives: 1}).Validate(false))
	assert.ErrorIs(t, pet.NewPet(pet.Cat{}).Validate(false), pet.ErrNoLives)
	assert.NilError(t, pet.NewPet(&pet.Dog{}).Validate(false))
	assert.ErrorIs(t, pet.Pet{}.Validate(false), validator.ErrNil)
	assert.ErrorIs(t, pet.NewPet(pet.Pet_Unknown{}).Validate(false), validator.ErrOneOf)
}

func TestMarshalErrors(t *testing.T) {
	_, err := json.Marshal(pet.Pet{})
	assert.ErrorIs(t, err, validator.ErrNil)

	_, err = json.Marshal(pet.NewPet(pet.Pet_Unknown{}))
	assert.ErrorIs(t, err, validator.ErrEncode)

	_, err = xml.Marshal(pet.Pet{})
	assert.ErrorIs(t, err, validator.ErrNil)

	_, err = xml.Marshal(pet.NewPet(pet.Pet_Unknown{}))
	assert.ErrorIs(t, err, validator.ErrEncode)
}

// house holds pets, as XML elements.
type house struct {
	XMLName xml.Name  `xml:"house"`
	Pets    []pet.Pet `xml:"pet"`
}

func TestXmlRoundTrip(t *testing.T) {
	h := house{Pets: []pet.Pet{
		pet.NewPet(pet.Cat{Name: "tama", Lives: 9}),
		pet.NewPet(&pet.Dog{Kind: "shiba", Good: true}),
	}}

	b, err := xml.Marshal(h)
	assert.NilError(t, err)
	assert.Equal(
		t,
		string(b),
		`<house><pet kind="cat"><name>tama</name><lives>9</lives></pet>`+
			`<pet kind="dog"><breed>shiba</breed><good>true</good></pet></house>`,
	)

	var got house
	assert.NilError(t, xml.Unmarshal(b, &got))
	assert.Equal(t, len(got.Pets), 2)
	assert.DeepEqual(t, got.Pets[0].Value(), h.Pets[0].Value())
	assert.DeepEqual(t, got.Pets[1].Value(), h.Pets[1].Value())
}

func TestXmlUnknown(t *testing.T) {
	src := `<house><pet kind="bird"><wings>2</wings></pet><pet><fins>1</fins></pet>` +
		`<pet kind="Fish"><fins>3</fins></pet></house>`

	var got house
	assert.NilError(t, xml.Unmarshal([]byte(src), &got))
	assert.Equal(t, len(got.Pets), 3)

	u, ok := got.Pets[0].Value().(pet.Pet_Unknown)
	assert.Assert(t, ok, "%T", got.Pets[0].Value())
	assert.DeepEqual(t, []any{u.Tag, u.HasTag, u.Json == nil}, []any{"bird", true, true})
	assert.ErrorContains(t, got.Pets[0].Validate(false), `names no variant: "bird"`)

	u, ok = got.Pets[1].Value().(pet.Pet_Unknown)
	assert.Assert(t, ok, "%T", got.Pets[1].Value())
	assert.Equal(t, u.HasTag, false)
	assert.ErrorIs(t, got.Pets[1].Validate(false), validator.ErrOneOf)

	// An unknown element is skipped whole, so the next one decodes.
	assert.DeepEqual(t, got.Pets[2].Value(), pet.Fish{Fins: 3})
}

func TestCrossPackageVariant(t *testing.T) {
	s := shape.NewShape(&circle.Circle{Radius: 2})

	b, err := json.Marshal(s)
	assert.NilError(t, err)
	assert.Equal(t, string(b), `{"type":"Circle","radius":2}`)

	var got shape.Shape
	assert.NilError(t, json.Unmarshal(b, &got))
	assert.DeepEqual(t, got.Value(), &circle.Circle{Radius: 2})

	var w strings.Builder

	got.Value().Draw(&w, 2)
	assert.Equal(t, w.String(), "circle 4")

	// Shape_Unknown implements a method with parameters.
	shape.NewShape(shape.Shape_Unknown{}).Value().Draw(&w)

	x, err := xml.Marshal(shape.NewShape(shape.Square{Side: 1}))
	assert.NilError(t, err)
	assert.Equal(t, string(x), `<Shape type="square"><side>1</side></Shape>`)

	var fromXml shape.Shape
	assert.NilError(t, xml.Unmarshal(x, &fromXml))
	assert.DeepEqual(t, fromXml.Value(), shape.Square{Side: 1})
	assert.Assert(t, !errors.Is(fromXml.Validate(false), validator.ErrOneOf))
}
