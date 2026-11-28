// Package third is named unlike its directory, so that a file naming its
// types imports it under its own name.
package third

import "encoding/json/jsontext"

// Item is raw JSON text that is an array.
//
//kama:validate kind("array")
type Item jsontext.Value

// RawJson marks Item as raw JSON text.
func (v Item) RawJson() jsontext.Value { return jsontext.Value(v) }
