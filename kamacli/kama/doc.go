// Package kama is the service behind the kama binary.
package kama

// kama-simple, not kama, runs the workflow of kama.yaml: kama needs the
// files the workflow generates to build.
//go:generate go run github.com/ngicks/kama/kamalib/cmd/kama-simple -C ..
