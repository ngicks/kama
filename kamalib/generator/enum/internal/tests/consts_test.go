package tests

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/enum/internal/fixture/consts"
)

func TestIsConst(t *testing.T) {
	for _, tc := range []struct {
		name string
		got  bool
		want bool
	}{
		{name: "color", got: consts.IsColor(consts.ColorRed), want: true},
		{name: "color by value", got: consts.IsColor("Blue"), want: true},
		{name: "no color", got: consts.IsColor("nope"), want: false},
		{name: "mode", got: consts.IsMode(consts.ModeNone), want: true},
		{name: "no mode", got: consts.IsMode("None"), want: false},
		{name: "ratio", got: consts.IsRatio(consts.RatioHalf), want: true},
		{name: "no ratio", got: consts.IsRatio(0.25), want: false},
		{name: "level", got: consts.IsLevel(consts.LevelMax), want: true},
		{name: "no level", got: consts.IsLevel(5), want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.got, tc.want)
		})
	}
}
