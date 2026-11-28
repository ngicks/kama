package documents

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamaruntime/validator"

	"github.com/ngicks/kama/kamalib/generator/jsonschema/internal/fixture/documents/gen"
	v1 "github.com/ngicks/kama/kamalib/generator/jsonschema/internal/fixture/documents/gen/v1"
	v2 "github.com/ngicks/kama/kamalib/generator/jsonschema/internal/fixture/documents/gen/v2"
)

func TestOrder(t *testing.T) {
	var v gen.Order
	assert.NilError(t, json.Unmarshal([]byte(`{
		"buyer": {"name": "a", "balance": {"amount": 1, "currency": "EUR"},
			"employer": {"name": "c", "members": [{"name": "b"}]}},
		"items": [{"sku": "x", "price": 2}]}`), &v))

	assert.Equal(t, v.Buyer.Name, "a")
	assert.Equal(t, v.Buyer.Employer.Value().Members.Value()[0].Name, "b")
	assert.Equal(t, v.Buyer.Balance.Value().Currency, gen.MoneyCurrency("EUR"))
	assert.DeepEqual(t, v.Items, []v1.Item{{Sku: "x", Price: 2}})
	assert.NilError(t, v.Validate(false))

	items := `"items": [{"sku": "x", "price": 2}]`

	for text, kind := range map[string]error{
		`{"buyer": {"name": "a"}}`:                                       validator.ErrRequired,
		`{"buyer": {"name": ""}, ` + items + `}`:                         validator.ErrLength,
		`{"buyer": {"name": "a"}, "items": []}`:                          validator.ErrLength,
		`{"buyer": {"name": "a", "employer": {}}, ` + items + `}`:        validator.ErrRequired,
		`{"buyer": {"name": "a"}, "items": [{"sku": "x", "price": -1}]}`: validator.ErrCompare,
		`{"buyer": {"name": "a", "balance": {"amount": 1, "currency": "eur"}}, ` +
			items + `}`: validator.ErrPattern,
	} {
		var v gen.Order
		assert.ErrorIs(t, json.Unmarshal([]byte(text), &v), kind, text)
	}
}

func TestItems(t *testing.T) {
	var one v1.Item
	assert.NilError(t, json.Unmarshal([]byte(`{"sku": "x", "price": 0}`), &one))
	assert.NilError(t, one.Validate(false))
	assert.ErrorIs(t, json.Unmarshal([]byte(`{"sku": "x"}`), &one), validator.ErrRequired)

	var two v2.Item
	assert.NilError(t, json.Unmarshal([]byte(`{"base": {"sku": "y", "price": 1},
		"cost": {"amount": 3, "currency": "USD"}, "meta": {"a": 1}}`), &two))
	assert.Equal(t, two.Base.Sku, "y")
	assert.Equal(t, two.Cost.Value().Currency, gen.MoneyCurrency("USD"))
	assert.DeepEqual(t, two.Meta.Value(), jsontext.Value(`{"a": 1}`))
	assert.NilError(t, two.Validate(false))

	base := `"base": {"sku": "y", "price": 1}`

	for text, kind := range map[string]error{
		`{"base": {"sku": "y"}}`:                                   validator.ErrRequired,
		`{` + base + `, "cost": {"amount": 1, "currency": "usd"}}`: validator.ErrPattern,
		// The members of meta are checked by the Validate of gen.MoneyMeta.
		`{` + base + `, "meta": {"a": 1, "b": 2, "c": 3}}`: validator.ErrLength,
		`{` + base + `, "meta": {}}`:                       validator.ErrLength,
	} {
		var v v2.Item
		assert.ErrorIs(t, json.Unmarshal([]byte(text), &v), kind, text)
	}

	assert.ErrorIs(
		t,
		gen.MoneyMeta(`{"a": 1, "b": 2, "c": 3}`).Validate(false),
		validator.ErrLength,
	)
}

func TestNote(t *testing.T) {
	var v gen.Note
	assert.NilError(t, json.Unmarshal([]byte(`{"text": "hi"}`), &v))
	assert.Equal(t, v.Text, "hi")

	assert.ErrorIs(t, json.Unmarshal([]byte(`{"text": "far too long"}`), &v), validator.ErrLength)
}
