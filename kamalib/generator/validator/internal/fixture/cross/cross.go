// Package cross names types of other packages in ref and decode, without
// importing those packages itself.
package cross

import (
	"encoding/json/jsontext"
)

// Doc is raw JSON text whose member a is a v1.Item of cross/one, b a
// v1.Item of cross/two, pet a v1.Pet of cross/one and c a third.Item. Its other members
// are null unless the v1.Item of cross/one evaluates them.
//
//kama:validate props(field("a", ref("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/one/v1.Item")), field("b", ref("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/two/v1.Item")), field("pet", decode("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/one/v1.Pet")), field("c", ref("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/three.Item")))
//kama:validate unevalprops(ref("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/one/v1.Item") or props(field("a"), field("b"), field("pet"), field("c")), kind("null"))
type Doc jsontext.Value

// RawJson marks Doc as raw JSON text.
func (v Doc) RawJson() jsontext.Value { return jsontext.Value(v) }

// Encoded is a struct whose encoding holds a member item, a v1.Item of
// cross/two.
//
//kama:validate hook=False, json(props(field("item", ref("github.com/ngicks/kama/kamalib/generator/validator/internal/fixture/cross/two/v1.Item"))))
type Encoded struct {
	Item jsontext.Value `json:"item"`
}
