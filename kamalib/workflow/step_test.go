package workflow

import (
	"context"
	"reflect"
	"testing"

	"gotest.tools/v3/assert"
)

// stepProc is a step counting its runs. The count outlives a run, so it
// lives on the proc.
type stepProc struct {
	runs int
}

func (*stepProc) ParamType() reflect.Type       { return nil }
func (*stepProc) InTypes() []reflect.Type       { return nil }
func (*stepProc) OutTypes() []reflect.Type      { return nil }
func (*stepProc) AsInputType() reflect.Type     { return nil }
func (*stepProc) CleanUp(context.Context) error { return nil }

func (p *stepProc) Instantiate(context.Context, bool) (Instance, error) {
	return &stepInst{proc: p}, nil
}

type stepInst struct{ proc *stepProc }

func (*stepInst) Param() error { return nil }
func (*stepInst) In()          {}
func (*stepInst) Out()         {}

func (i *stepInst) Run(context.Context, Reporter) error {
	i.proc.runs++
	return nil
}

// TestProcPerStep builds two steps of one kind, which get a Proc each, and
// reads the state of each from its Proc across two runs.
func TestProcPerStep(t *testing.T) {
	reg := NewRegistry()
	assert.NilError(t, reg.Register("step", func() Proc { return &stepProc{} }))

	g, err := Spec{Version: SpecVersion, Steps: map[string]Step{
		"a": {Proc: "step"},
		"b": {Proc: "step", After: Names{"a"}},
	}}.Build(t.Context(), reg)
	assert.NilError(t, err)

	a, ok := g.Proc("a")
	assert.Assert(t, ok)

	b, ok := g.Proc("b")
	assert.Assert(t, ok)
	assert.Assert(t, a != b)

	assert.NilError(t, g.Run(t.Context(), ProgressControl{}))
	assert.NilError(t, g.Run(t.Context(), ProgressControl{}))

	assert.Equal(t, a.(*stepProc).runs, 2)
	assert.Equal(t, b.(*stepProc).runs, 2)

	_, ok = g.Proc("c")
	assert.Assert(t, !ok)
}
