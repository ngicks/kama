package enum

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/zz_util/gentest"
	"github.com/ngicks/kama/kamalib/proc/gopackages"
)

func TestProcInputSkipFormat(t *testing.T) {
	f, _ := gentest.Stage(t, nil)

	for _, skip := range []bool{false, true} {
		in, _, err := procInput(t.Context(), ProcParam{SkipFormat: skip}, &gopackages.Packages{}, f)
		assert.NilError(t, err)
		assert.Equal(t, in.SkipFormat, skip)
	}
}
