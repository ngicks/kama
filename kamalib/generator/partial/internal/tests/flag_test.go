package tests

import (
	"errors"
	"flag"
	"io"
	"testing"
	"time"

	"github.com/ngicks/option/und"
	"github.com/spf13/pflag"
	"gotest.tools/v3/assert"

	"github.com/ngicks/kama/kamalib/generator/partial/internal/fixture/model"
)

var (
	_ model.PartialFlagSet  = (*flag.FlagSet)(nil)
	_ model.PartialPFlagSet = (*pflag.FlagSet)(nil)
)

func parsePFlags(t *testing.T, args ...string) (model.FlagsPartial, error) {
	t.Helper()

	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)

	var p model.FlagsPartial
	p.RegisterPFlags(fs, "")
	assert.NilError(t, fs.Parse(args))
	err := p.FromPFlagSet(fs, "")

	return p, err
}

func TestFromPFlagSet(t *testing.T) {
	p, err := parsePFlags(t,
		"--name", "a", "-v", "--count=2", "--size", "3", "--workers", "4", "--limit", "5",
		"--ratio", "0.5", "-t", "1s", "--tag", "a", "--tag", "b", "--label", "k=v",
		"-l", "debug", "--since", "2020-01-02T03:04:05Z", "--mode", "m", "--host", "h",
		"--retry", "6", "--nick", "n", "--port", "8080", "--min-level", "info",
	)
	assert.NilError(t, err)

	want := model.FlagsPartial{
		Name:     und.Defined("a"),
		Verbose:  und.Defined(true),
		Count:    und.Defined(2),
		Size:     und.Defined(int64(3)),
		Workers:  und.Defined(uint(4)),
		Limit:    und.Defined(uint64(5)),
		Ratio:    und.Defined(0.5),
		Timeout:  und.Defined(time.Second),
		Tags:     und.Defined([]string{"a", "b"}),
		Labels:   und.Defined(map[string]string{"k": "v"}),
		Level:    und.Defined(model.LogLevelDebug),
		Since:    und.Defined(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)),
		Mode:     und.Defined(model.Mode("m")),
		Hosts:    und.Defined(model.Hosts{"h"}),
		Retry:    und.Defined(6),
		Nick:     und.Defined("n"),
		Port:     und.Defined(8080),
		MinLevel: und.Defined(model.LogLevelInfo),
	}
	equal(t, p, want)
}

func TestFromPFlagSetUnchanged(t *testing.T) {
	p, err := parsePFlags(t, "-n", "a")
	assert.NilError(t, err)
	equal(t, p, model.FlagsPartial{Name: und.Defined("a")})

	base := model.FlagsPartial{
		Name:      und.Defined("base"),
		Count:     und.Defined(9),
		Unflagged: und.Defined("u"),
	}
	equal(t, base.Merge(p), model.FlagsPartial{
		Name:      und.Defined("a"),
		Count:     und.Defined(9),
		Unflagged: und.Defined("u"),
	})
}

func TestFromPFlagSetTextError(t *testing.T) {
	_, err := parsePFlags(t, "--level", "nope")
	assert.ErrorContains(t, err, "flag --level")
	assert.ErrorContains(t, err, `unknown level "nope"`)
}

func TestFromPFlagSetZeroValue(t *testing.T) {
	p, err := parsePFlags(t, "--count=0", "--verbose=false", "--name=")
	assert.NilError(t, err)
	equal(t, p, model.FlagsPartial{
		Name:    und.Defined(""),
		Verbose: und.Defined(false),
		Count:   und.Defined(0),
	})
}

func TestFromPFlagSetKeepsFields(t *testing.T) {
	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)
	p := model.FlagsPartial{
		Name:      und.Defined("base"),
		Count:     und.Defined(9),
		Verbose:   und.Null[bool](),
		Unflagged: und.Defined("u"),
	}
	p.RegisterPFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"--count", "5"}))
	assert.NilError(t, p.FromPFlagSet(fs, ""))
	equal(t, p, model.FlagsPartial{
		Name:      und.Defined("base"),
		Count:     und.Defined(5),
		Verbose:   und.Null[bool](),
		Unflagged: und.Defined("u"),
	})
}

func TestPFlagsPrefixTwice(t *testing.T) {
	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)

	var src, dest model.FlagsPartial
	src.RegisterPFlags(fs, "src-")
	dest.RegisterPFlags(fs, "dest-")
	assert.NilError(t, fs.Parse([]string{
		"--src-name", "a", "--src-count", "1",
		"--dest-name", "b", "--dest-verbose", "--dest-level", "info",
	}))
	assert.NilError(t, src.FromPFlagSet(fs, "src-"))
	assert.NilError(t, dest.FromPFlagSet(fs, "dest-"))

	equal(t, src, model.FlagsPartial{Name: und.Defined("a"), Count: und.Defined(1)})
	equal(t, dest, model.FlagsPartial{
		Name:    und.Defined("b"),
		Verbose: und.Defined(true),
		Level:   und.Defined(model.LogLevelInfo),
	})
}

func TestPFlagsPrefixShorthand(t *testing.T) {
	plain := pflag.NewFlagSet("x", pflag.ContinueOnError)

	var p model.FlagsPartial
	p.RegisterPFlags(plain, "")

	for _, s := range []string{"n", "v", "t", "l"} {
		assert.Assert(t, plain.ShorthandLookup(s) != nil, s)
	}

	prefixed := pflag.NewFlagSet("x", pflag.ContinueOnError)
	p.RegisterPFlags(prefixed, "src-")

	for _, s := range []string{"n", "v", "t", "l"} {
		assert.Assert(t, prefixed.ShorthandLookup(s) == nil, s)
	}

	assert.Equal(t, prefixed.Lookup("src-name").Shorthand, "")
	assert.Assert(t, prefixed.Lookup("name") == nil)
}

func TestPFlagsPrefixError(t *testing.T) {
	fs := failingGetInt{pflag.NewFlagSet("x", pflag.ContinueOnError)}

	var p model.FlagsPartial
	p.RegisterPFlags(fs, "src-")
	assert.NilError(t, fs.Parse([]string{"--src-count", "1"}))

	err := p.FromPFlagSet(fs, "src-")
	assert.ErrorIs(t, err, errGet)
	assert.ErrorContains(t, err, "flag --src-count:")

	text := pflag.NewFlagSet("x", pflag.ContinueOnError)
	p.RegisterPFlags(text, "src-")
	assert.NilError(t, text.Parse([]string{"--src-level", "nope"}))
	assert.ErrorContains(t, p.FromPFlagSet(text, "src-"), "flag --src-level:")
}

var errGet = errors.New("get failed")

// failingGetInt is a flag set whose GetInt fails.
type failingGetInt struct {
	*pflag.FlagSet
}

func (failingGetInt) GetInt(string) (int, error) { return 0, errGet }

func TestFromPFlagSetGetError(t *testing.T) {
	fs := failingGetInt{pflag.NewFlagSet("x", pflag.ContinueOnError)}

	var p model.FlagsPartial
	p.RegisterPFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"--name", "a", "--count", "1"}))

	err := p.FromPFlagSet(fs, "")
	assert.ErrorIs(t, err, errGet)
	assert.ErrorContains(t, err, "flag --count")
}

func TestFromPFlagSetGetErrorUnchanged(t *testing.T) {
	fs := failingGetInt{pflag.NewFlagSet("x", pflag.ContinueOnError)}

	var p model.FlagsPartial
	p.RegisterPFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"--name", "a"}))

	// GetInt is not called for a flag not set.
	assert.NilError(t, p.FromPFlagSet(fs, ""))
	equal(t, p, model.FlagsPartial{Name: und.Defined("a")})
}

func newFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	return fs
}

func TestRegisterFlags(t *testing.T) {
	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")
	equal(t, p, model.FlagsPartial{})

	assert.NilError(t, fs.Parse([]string{
		"-name", "a", "-verbose", "-count=0x10", "-size", "-3", "-workers", "4", "-limit", "5",
		"-ratio", "0.5", "-timeout", "1s", "-tag", "a,b", "-tag", "c",
		"-label", "k=v=w,x", "-label", "l=", "-level", "debug",
		"-since", "2020-01-02T03:04:05Z", "-mode", "m", "-host", "h", "-host", "i",
		"-retry", "6", "-nick", "n", "-port", "8080", "-min-level", "info",
	}))

	equal(t, p, model.FlagsPartial{
		Name:     und.Defined("a"),
		Verbose:  und.Defined(true),
		Count:    und.Defined(16),
		Size:     und.Defined(int64(-3)),
		Workers:  und.Defined(uint(4)),
		Limit:    und.Defined(uint64(5)),
		Ratio:    und.Defined(0.5),
		Timeout:  und.Defined(time.Second),
		Tags:     und.Defined([]string{"a,b", "c"}),
		Labels:   und.Defined(map[string]string{"k": "v=w,x", "l": ""}),
		Level:    und.Defined(model.LogLevelDebug),
		Since:    und.Defined(time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)),
		Mode:     und.Defined(model.Mode("m")),
		Hosts:    und.Defined(model.Hosts{"h", "i"}),
		Retry:    und.Defined(6),
		Nick:     und.Defined("n"),
		Port:     und.Defined(8080),
		MinLevel: und.Defined(model.LogLevelInfo),
	})
}

func TestRegisterFlagsZeroValue(t *testing.T) {
	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"-count=0", "-verbose=false", "-name=", "-tag="}))
	equal(t, p, model.FlagsPartial{
		Name:    und.Defined(""),
		Verbose: und.Defined(false),
		Count:   und.Defined(0),
		Tags:    und.Defined([]string{""}),
	})
}

// TestRegisterFlagsReplacesHeld replaces the value a field held at the first
// occurrence of its flag, without writing to the held slice or map, and
// keeps the fields of the flags not given.
func TestRegisterFlagsReplacesHeld(t *testing.T) {
	tags := make([]string, 1, 4)
	tags[0] = "held"
	labels := map[string]string{"held": "1"}
	p := model.FlagsPartial{
		Name:      und.Defined("base"),
		Verbose:   und.Null[bool](),
		Tags:      und.Defined(tags),
		Labels:    und.Defined(labels),
		Hosts:     und.Defined(model.Hosts{"kept"}),
		Unflagged: und.Defined("u"),
	}

	fs := newFlagSet()
	p.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{
		"-tag", "a", "-label", "a=1", "-tag", "b", "-label", "b=2", "-label", "a=3",
	}))
	equal(t, p, model.FlagsPartial{
		Name:      und.Defined("base"),
		Verbose:   und.Null[bool](),
		Tags:      und.Defined([]string{"a", "b"}),
		Labels:    und.Defined(map[string]string{"a": "3", "b": "2"}),
		Hosts:     und.Defined(model.Hosts{"kept"}),
		Unflagged: und.Defined("u"),
	})
	assert.DeepEqual(t, tags, []string{"held"})
	assert.DeepEqual(t, labels, map[string]string{"held": "1"})
}

func TestRegisterFlagsPrefixTwice(t *testing.T) {
	fs := newFlagSet()

	var src, dest model.FlagsPartial
	src.RegisterFlags(fs, "src-")
	dest.RegisterFlags(fs, "dest-")
	assert.Assert(t, fs.Lookup("name") == nil)
	assert.NilError(t, fs.Parse([]string{
		"-src-tag", "a", "-dest-tag", "b", "-src-tag", "c", "-dest-verbose",
	}))
	equal(t, src, model.FlagsPartial{Tags: und.Defined([]string{"a", "c"})})
	equal(t, dest, model.FlagsPartial{
		Tags:    und.Defined([]string{"b"}),
		Verbose: und.Defined(true),
	})
}

func TestRegisterFlagsIgnoresShort(t *testing.T) {
	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")

	for _, s := range []string{"n", "v", "t", "l"} {
		assert.Assert(t, fs.Lookup(s) == nil, s)
	}

	assert.Equal(t, fs.Lookup("name").Usage, "the name")
}

func TestRegisterFlagsParseError(t *testing.T) {
	for _, c := range []struct {
		name, arg, want string
	}{
		{"verbose", "maybe", "invalid syntax"},
		{"count", "1.5", "invalid syntax"},
		{"count", "9223372036854775808", "value out of range"},
		{"size", "x", "invalid syntax"},
		{"workers", "-1", "invalid syntax"},
		{"limit", "18446744073709551616", "value out of range"},
		{"ratio", "x", "invalid syntax"},
		{"timeout", "1", "missing unit"},
		{"label", "novalue", `"novalue" must be formatted as key=value`},
		{"level", "nope", `unknown level "nope"`},
		{"since", "today", "cannot parse"},
	} {
		t.Run(c.name+"="+c.arg, func(t *testing.T) {
			fs := newFlagSet()

			var p model.FlagsPartial
			p.RegisterFlags(fs, "src-")

			err := fs.Parse([]string{"-src-" + c.name + "=" + c.arg})
			assert.ErrorContains(t, err, "-src-"+c.name)
			assert.ErrorContains(t, err, c.want)
			equal(t, p, model.FlagsPartial{})
		})
	}
}

// TestRegisterFlagsOnPflag parses with pflag what RegisterFlags binds.
func TestRegisterFlagsOnPflag(t *testing.T) {
	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"--verbose", "--tag", "a", "--tag", "b"}))
	equal(t, p, model.FlagsPartial{
		Verbose: und.Defined(true),
		Tags:    und.Defined([]string{"a", "b"}),
	})
}
