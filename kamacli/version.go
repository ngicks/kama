// Package kamacli tells the version of the module kamacli.
package kamacli

import "github.com/ngicks/kama/kamacli/internal/libver"

// Version returns the version of the module kamacli, such as v0.1.0 or
// v0.1.1-devel.
func Version() string { return libver.Version }
