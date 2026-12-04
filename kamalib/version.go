// Package kamalib tells the version of the module kamalib.
package kamalib

import "github.com/ngicks/kama/kamalib/internal/libver"

// Version returns the version of the module kamalib, such as v0.1.0 or
// v0.1.1-devel.
func Version() string { return libver.Version }
