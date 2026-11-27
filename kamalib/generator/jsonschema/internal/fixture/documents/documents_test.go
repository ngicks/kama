package documents

import (
	"encoding/json/v2"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamaruntime/validator"

	"github.com/ngicks/kama/kamalib/generator/jsonschema/internal/fixture/documents/gen"
)

func TestOrder(t *testing.T) {
	var v gen.Order
	assert.NilError(t, json.Unmarshal([]byte(`{
		"buyer": {"name": "a", "balance": {"amount": 1, "currency": "EUR"},
			"employer": {"name": "c", "members": [{"name": "b"}]}},
		"items": [{"sku": "x", "price": {"amount": 2, "currency": "JPY"}}]}`), &v))

	assert.Equal(t, v.Buyer.Name, "a")
	assert.Equal(t, v.Buyer.Employer.Value().Members.Value()[0].Name, "b")
	assert.Equal(t, v.Items[0].Price.Currency, gen.MoneyCurrency("JPY"))

	items := `"items": [{"sku": "x", "price": {"amount": 2, "currency": "JPY"}}]`

	for text, kind := range map[string]error{
		`{"buyer": {"name": "a"}}`:                                validator.ErrRequired,
		`{"buyer": {"name": ""}, ` + items + `}`:                  validator.ErrLength,
		`{"buyer": {"name": "a"}, "items": []}`:                   validator.ErrLength,
		`{"buyer": {"name": "a", "employer": {}}, ` + items + `}`: validator.ErrRequired,
		`{"buyer": {"name": "a"}, "items": [{"sku": "x", "price": ` +
			`{"amount": -1, "currency": "JPY"}}]}`: validator.ErrCompare,
		`{"buyer": {"name": "a", "balance": {"amount": 1, "currency": "eur"}}, ` +
			items + `}`: validator.ErrPattern,
	} {
		var v gen.Order
		assert.ErrorIs(t, json.Unmarshal([]byte(text), &v), kind, text)
	}
}

func TestNote(t *testing.T) {
	var v gen.Note
	assert.NilError(t, json.Unmarshal([]byte(`{"text": "hi"}`), &v))
	assert.Equal(t, v.Text, "hi")

	assert.ErrorIs(t, json.Unmarshal([]byte(`{"text": "far too long"}`), &v), validator.ErrLength)
}
