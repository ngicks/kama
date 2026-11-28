// Package v1 declares types the package cross names through qualified
// ref and decode.
package v1

import "encoding/json/jsontext"

// Item is raw JSON text whose member id is an integer.
//
//kama:validate props(field("id", kind("integer")))
type Item jsontext.Value

// RawJson marks Item as raw JSON text.
func (v Item) RawJson() jsontext.Value { return jsontext.Value(v) }

// Pet is an object whose decoder rejects any other JSON kind.
type Pet struct {
	Name string `json:"name"`
}
