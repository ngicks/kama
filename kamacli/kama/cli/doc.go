// Package cli holds the CLI-presentation code of kama: rendering the
// resolved configuration, warnings and the report of bump-libver. The ./cmd
// wiring layer calls into this package and returns its error; presentation
// logic never lives under ./cmd itself.
package cli
