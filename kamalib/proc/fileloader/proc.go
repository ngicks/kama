// Package fileloader provides the proc that decodes a metadata file from an
// overlayfs.Fs.
package fileloader

import (
	"context"
	"fmt"
	"reflect"

	"github.com/ngicks/kama/kamalib/pkg/fileloader"
	"github.com/ngicks/kama/kamalib/pkg/overlayfs"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
	"github.com/ngicks/kama/kamalib/workflow"
)

func init() { workflow.Register("file.load", NewProc) }

// Document is a decoded metadata file.
type Document struct {
	// Path is the file that was decoded, relative to the project root.
	Path string
	// Data is the decoded content: maps, slices and scalars.
	Data any
}

// ProcParam configures Proc.
type ProcParam struct {
	// Base is the file path without extension, relative to the project root.
	Base string `json:"base"`
	// Formats are tried in order; earlier entries take priority. Empty means
	// toml, yaml, json.
	Formats []fileloader.Format `json:"formats"`
	// Unknown captures the keys of a param that name no field.
	Unknown map[string]any `json:",embed"`
}

// UnknownKeys implements workflow.UnknownKeyer.
func (p *ProcParam) UnknownKeys() [][]string { return unknownkey.Paths(p.Unknown) }

// Proc decodes the first file of a fileloader.PathInput found in the project.
// It keeps the document of the last run, which Document returns.
//
//	Param(ProcParam) error
//	In(*overlayfs.Fs)
//	Out()
//	AsInput() *Document
type Proc struct {
	loaded *Document
}

// NewProc returns a new Proc.
func NewProc() workflow.Proc { return &Proc{} }

// Document returns the document the last run decoded, and false when no
// run has decoded one. The AsInput value of the step is the same Document.
func (p *Proc) Document() (*Document, bool) { return p.loaded, p.loaded != nil }

func (*Proc) ParamType() reflect.Type { return reflect.TypeFor[ProcParam]() }

func (*Proc) InTypes() []reflect.Type {
	return []reflect.Type{reflect.TypeFor[*overlayfs.Fs]()}
}

func (*Proc) OutTypes() []reflect.Type { return nil }

func (*Proc) AsInputType() reflect.Type { return reflect.TypeFor[*Document]() }

func (p *Proc) Instantiate(context.Context, bool) (workflow.Instance, error) {
	return &instance{proc: p}, nil
}

func (*Proc) CleanUp(context.Context) error { return nil }

type instance struct {
	proc  *Proc
	input fileloader.PathInput
	fs    *overlayfs.Fs
}

func (i *instance) Param(p ProcParam) error {
	in, err := fileloader.PathInput(p).Normalize()
	if err != nil {
		return fmt.Errorf("fileloader: %w", err)
	}

	i.input = in

	return nil
}

func (i *instance) In(fs *overlayfs.Fs) { i.fs = fs }

func (i *instance) Out() {}

func (i *instance) Run(context.Context, workflow.Reporter) error {
	i.proc.loaded = nil

	var doc Document

	name, err := fileloader.Load(i.fs.FS(), i.input, &doc.Data)
	if err != nil {
		return err
	}

	doc.Path = name
	i.proc.loaded = &doc

	return nil
}

func (i *instance) AsInput() *Document { return i.proc.loaded }
