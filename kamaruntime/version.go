// Package kamaruntime tells the version of the module kamaruntime.
package kamaruntime

import "github.com/ngicks/kama/kamaruntime/internal/libver"

// Version returns the version of the module kamaruntime, such as v0.1.0 or
// v0.1.1-devel.
func Version() string { return libver.Version }
