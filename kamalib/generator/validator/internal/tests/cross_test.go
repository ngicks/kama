package tests

import (
	"encoding/json/jsontext"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross"
	"github.com/ngicks/kama/kamaruntime/validator"
)

func TestCrossDoc(t *testing.T) {
	for _, ok := range []string{
		`{"a": {"id": 1}, "b": {"name": "n"}, "pet": {"name": "p"}, "c": []}`,
		`{"id": 1}`,
		`{"x": null}`,
		`[]`,
	} {
		assert.NilError(t, cross.Doc(ok).Validate(false), ok)
	}

	cases := []struct {
		text    string
		pointer string
		kind    error
	}{
		{`{"a": {"id": "1"}}`, "/a/id", validator.ErrKind},
		{`{"b": {"name": 1}}`, "/b/name", validator.ErrKind},
		{`{"pet": 1}`, "/pet", validator.ErrDecode},
		{`{"c": {}}`, "/c", validator.ErrKind},
		// The v1.Item of cross/one evaluates id only when it holds.
		{`{"x": 1}`, "/x", validator.ErrKind},
		{`{"id": "1"}`, "/id", validator.ErrKind},
	}
	for _, tc := range cases {
		err := cross.Doc(tc.text).Validate(false)
		assert.ErrorIs(t, err, tc.kind, tc.text)
		assert.Assert(t, len(validator.At(err, tc.pointer)) > 0, "%s: %v", tc.text, err)
	}
}

func TestCrossEncoded(t *testing.T) {
	assert.NilError(t, (&cross.Encoded{Item: jsontext.Value(`{"name": "n"}`)}).Validate(false))

	err := (&cross.Encoded{Item: jsontext.Value(`{"name": 1}`)}).Validate(false)
	assert.ErrorIs(t, err, validator.ErrKind)
	assert.Assert(t, len(validator.At(err, "/item/name")) > 0, "%v", err)
}
