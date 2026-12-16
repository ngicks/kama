package tests

import (
	"testing"

	"github.com/ngicks/option/und"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/partial/internal/fixtureunknown/model"
)

func unknown(keys ...string) map[string]any {
	m := map[string]any{}
	for _, k := range keys {
		m[k] = true
	}

	return m
}

func leaf(keys ...string) und.Und[model.LeafPartial] {
	return und.Defined(model.LeafPartial{Unknown: unknown(keys...)})
}

func TestUnknownKeysNone(t *testing.T) {
	assert.Assert(t, model.RootPartial{}.UnknownKeys() == nil)
	assert.Assert(t, model.PlainPartial{}.UnknownKeys() == nil)
	assert.Assert(t, model.LeavesPartial{}.UnknownKeys() == nil)
	assert.Assert(t, model.LeafMapPartial{}.UnknownKeys() == nil)

	plain := model.PlainPartial{
		A: und.Defined(1),
		B: und.Defined([]int{1}),
		C: und.Defined(&model.PlainPartial{A: und.Defined(2)}),
	}
	assert.Assert(t, plain.UnknownKeys() == nil)
}

func TestUnknownKeysEveryShape(t *testing.T) {
	p := model.RootPartial{
		Unknown: unknown("zz", "aa"),
		Leaf:    leaf("l"),
		LeafPtr: leaf("lp"),
		Self:    und.Defined(&model.RootPartial{Unknown: unknown("s")}),
		Leaves: und.Defined(
			model.LeavesPartial{leaf("l0"), und.Null[model.LeafPartial](), leaf("l2")},
		),
		ByName:  und.Defined(model.LeafMapPartial{"b": leaf("vb"), "a": leaf("va")}),
		ById:    und.Defined(model.LeafIdMapPartial{9: leaf("v9"), 10: leaf("v10")}),
		Skipped: leaf("skipped"),
		InlinedPartial: model.InlinedPartial{
			Unknown: unknown("inl"),
		},
		TaggedPartial: model.TaggedPartial{
			Unknown: unknown("tag"),
		},
		Reporter: und.Defined(model.Reporter{Unknown: unknown("r")}),
		Reporters: und.Defined([]model.Reporter{
			{Unknown: unknown("r0")},
			{},
			{Unknown: unknown("r2")},
		}),
		Ptrs: und.Defined(map[string]model.PtrReporter{
			"y": {Unknown: unknown("py")},
			"x": {Unknown: unknown("px")},
		}),
		Direct: und.Defined(model.PtrReporter{Unknown: unknown("d")}),
		Nested: und.Defined([][]model.Reporter{{}, {{}, {Unknown: unknown("n")}}}),
	}

	assert.DeepEqual(t, p.UnknownKeys(), [][]string{
		{"aa"},
		{"zz"},
		{"leaf", "l"},
		{"leaf_ptr", "lp"},
		{"self", "s"},
		{"leaves", "0", "l0"},
		{"leaves", "2", "l2"},
		{"by_name", "a", "va"},
		{"by_name", "b", "vb"},
		// Integer keys are ordered by their text.
		{"by_id", "10", "v10"},
		{"by_id", "9", "v9"},
		{"inl"},
		{"tagged", "tag"},
		{"reporter", "r"},
		{"reporters", "0", "r0"},
		{"reporters", "2", "r2"},
		{"ptrs", "x", "px"},
		{"ptrs", "y", "py"},
		{"direct", "d"},
		{"nested", "1", "1", "n"},
	})
}

func TestUnknownKeysNested(t *testing.T) {
	p := model.RootPartial{
		Self: und.Defined(&model.RootPartial{
			Self: und.Defined(&model.RootPartial{
				Leaves: und.Defined(model.LeavesPartial{leaf("deep")}),
			}),
		}),
	}

	assert.DeepEqual(t, p.UnknownKeys(), [][]string{{"self", "self", "leaves", "0", "deep"}})
}

func TestUnknownKeysNullAndNil(t *testing.T) {
	p := model.RootPartial{
		Leaf:      und.Null[model.LeafPartial](),
		Self:      und.Defined[*model.RootPartial](nil),
		Leaves:    und.Null[model.LeavesPartial](),
		ByName:    und.Defined[model.LeafMapPartial](nil),
		Reporters: und.Null[[]model.Reporter](),
	}

	assert.Assert(t, p.UnknownKeys() == nil)
}

func TestUnknownKeysOwnSlices(t *testing.T) {
	p := model.RootPartial{Leaves: und.Defined(model.LeavesPartial{leaf("a", "b")})}

	got := p.UnknownKeys()
	got[0] = append(got[0], "x")

	assert.DeepEqual(t, got[1], []string{"leaves", "0", "b"})
}
