// Package cli holds the CLI-presentation code of kama: rendering the
// resolved configuration, warnings, the version, the module listing of ver
// ls and the reports of ver bump. The ./cmd wiring layer calls into this package and returns
// its error; presentation logic never lives under ./cmd itself.
package cli
