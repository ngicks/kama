// Package v1 shares its name with the package of cross/one/v1, so that a
// file naming types of both imports one of them under another name.
package v1

import "encoding/json/jsontext"

// Item is raw JSON text whose member name is a string.
//
//kama:validate props(field("name", kind("string")))
type Item jsontext.Value

// RawJson marks Item as raw JSON text.
func (v Item) RawJson() jsontext.Value { return jsontext.Value(v) }
