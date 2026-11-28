package nullunion

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"reflect"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/ngicks/option/opt"
	"github.com/ngicks/option/und"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamaruntime/validator"
)

// allFields compares unexported fields too, such as those of opt.Option.
var allFields = gocmp.Exporter(func(reflect.Type) bool { return true })

func TestRoot(t *testing.T) {
	cases := []struct {
		in   string
		want Choice
	}{
		{`null`, Choice(opt.None[ChoiceValue]())},
		{`"s"`, Choice(opt.Some(ChoiceValue{Kind: ChoiceValue_String{String: "s"}}))},
		{`3`, Choice(opt.Some(ChoiceValue{Kind: ChoiceValue_Integer{Integer: 3}}))},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			var v Choice
			assert.NilError(t, json.Unmarshal([]byte(tc.in), &v))
			assert.DeepEqual(t, v, tc.want, allFields)

			out, err := json.Marshal(v)
			assert.NilError(t, err)
			assert.Equal(t, string(out), tc.in)
		})
	}
}

func TestRootRejects(t *testing.T) {
	var v Choice

	err := json.Unmarshal([]byte(`true`), &v)
	assert.ErrorIs(t, err, validator.ErrOneOf)
}

func TestHolder(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Holder
	}{
		{
			"null of required and absent optional",
			`{"req":null,"reqType":null}`,
			Holder{},
		},
		{
			"null of optional",
			`{"req":null,"reqType":null,"opt":null}`,
			Holder{Opt: und.Null[HolderOpt]()},
		},
		{
			"each member",
			`{"req":{"n":1},"reqType":"s","opt":"o","list":[true,null,2]}`,
			Holder{
				Req:     opt.Some(HolderReq{Kind: HolderReq_Item{Item: Item{N: 1}}}),
				ReqType: opt.Some(HolderReqType{Kind: HolderReqType_String{String: "s"}}),
				Opt:     und.Defined(HolderOpt{Kind: HolderOpt_String{String: "o"}}),
				List: opt.Some([]opt.Option[HolderListItem]{
					opt.Some(HolderListItem{Kind: HolderListItem_Boolean{Boolean: true}}),
					opt.None[HolderListItem](),
					opt.Some(HolderListItem{Kind: HolderListItem_Integer{Integer: 2}}),
				}),
			},
		},
		{
			"several null members of an anyOf",
			`{"req":"r","reqType":1.5,"twoNulls":null}`,
			Holder{
				Req:      opt.Some(HolderReq{Kind: HolderReq_String{String: "r"}}),
				ReqType:  opt.Some(HolderReqType{Kind: HolderReqType_Number{Number: 1.5}}),
				TwoNulls: und.Null[HolderTwoNulls](),
			},
		},
		{
			"a oneOf whose other member admits null keeps its null member",
			`{"req":null,"reqType":null,"overlap":3}`,
			Holder{
				Overlap: opt.Some(HolderOverlap{Kind: HolderOverlap_Integer{Integer: 3}}),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var v Holder
			assert.NilError(t, json.Unmarshal([]byte(tc.in), &v))
			assert.DeepEqual(t, v, tc.want, allFields)

			out, err := json.Marshal(v)
			assert.NilError(t, err)
			assert.Equal(t, canonical(t, out), canonical(t, []byte(tc.in)))
		})
	}
}

func TestHolderRejects(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		pointers []string
		kind     error
	}{
		{"missing required", `{"reqType":null}`, []string{"/req"}, validator.ErrRequired},
		{"no member", `{"req":true,"reqType":null}`, []string{"/req"}, validator.ErrOneOf},
		{
			"null matching two members of a oneOf",
			`{"req":null,"reqType":null,"overlap":null}`,
			[]string{"/overlap"},
			validator.ErrOneOf,
		},
		{
			"null a keyword beside the union rejects",
			`{"req":null,"reqType":null,"ruled":null}`,
			[]string{"/ruled"},
			validator.ErrOr,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var v Holder

			err := json.Unmarshal([]byte(tc.in), &v)

			se, ok := errors.AsType[*json.SemanticError](err)
			assert.Assert(t, ok, "%T: %v", err, err)
			assert.DeepEqual(t, validator.Pointers(se.Err), tc.pointers)
			assert.ErrorIs(t, se.Err, tc.kind)
		})
	}
}

func canonical(t *testing.T, b []byte) string {
	t.Helper()

	v := jsontext.Value(b)
	assert.NilError(t, v.Canonicalize())

	return string(v)
}
