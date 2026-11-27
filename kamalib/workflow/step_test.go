package workflow

import (
	"context"
	"errors"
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

// settingProc takes the setting allow_type_errors and records it.
type settingProc struct {
	stepProc
	got map[string]any
}

func (*settingProc) ParamType() reflect.Type { return reflect.TypeFor[map[string]any]() }
func (*settingProc) SettingKeys() []string   { return []string{"allow_type_errors"} }

func (p *settingProc) Instantiate(context.Context, bool) (Instance, error) {
	return &settingInst{proc: p}, nil
}

type settingInst struct {
	proc  *settingProc
	param map[string]any
}

func (i *settingInst) Param(p map[string]any) error { i.param = p; return nil }
func (*settingInst) In()                            {}
func (*settingInst) Out()                           {}
func (*settingInst) Run(context.Context, Reporter) error {
	return nil
}

func (i *settingInst) Settings(s map[string]any) error {
	if _, ok := i.param["allow_type_errors"]; ok {
		return errors.New("the param holds a setting")
	}

	i.proc.got = s

	return nil
}

// TestSettings gives a setting through the defaults of a spec, which a
// step overrides with true or false and another step takes as it is.
func TestSettings(t *testing.T) {
	reg := NewRegistry()
	assert.NilError(t, reg.Register("set", func() Proc { return &settingProc{} }))
	assert.NilError(t, reg.Register("step", func() Proc { return &stepProc{} }))

	g, err := Spec{
		Version:  SpecVersion,
		Defaults: map[string]any{"allow_type_errors": true, "nope": 1},
		Steps: map[string]Step{
			"inherit": {Proc: "set", Param: map[string]any{"x": 1}},
			"strict":  {Proc: "set", Param: map[string]any{"allow_type_errors": false}},
			"other":   {Proc: "step"},
		},
	}.Build(t.Context(), reg)
	assert.NilError(t, err)
	assert.NilError(t, g.Run(t.Context(), ProgressControl{}))

	inherit, _ := g.Proc("inherit")
	strict, _ := g.Proc("strict")

	assert.DeepEqual(t, inherit.(*settingProc).got, map[string]any{"allow_type_errors": true})
	assert.DeepEqual(t, strict.(*settingProc).got, map[string]any{"allow_type_errors": false})

	assert.Equal(t, len(g.Warnings()), 1, "%v", g.Warnings())
	assert.ErrorIs(t, g.Warnings()[0], ErrUnknownKey)
	assert.ErrorContains(t, g.Warnings()[0], "defaults.nope")

	g, err = Spec{Version: SpecVersion, Steps: map[string]Step{"bare": {Proc: "set"}}}.
		Build(t.Context(), reg)
	assert.NilError(t, err)
	assert.NilError(t, g.Run(t.Context(), ProgressControl{}))

	bare, _ := g.Proc("bare")
	assert.DeepEqual(t, bare.(*settingProc).got, map[string]any{})
}
