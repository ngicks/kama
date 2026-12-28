package tests

import (
	"errors"
	"flag"
	"io"
	"strings"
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

func parseFlags(t *testing.T, args ...string) (model.FlagsPartial, error) {
	t.Helper()

	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse(args))
	equal(t, p, model.FlagsPartial{})

	err := p.FromFlagSet(fs, "")

	return p, err
}

func TestFromFlagSet(t *testing.T) {
	p, err := parseFlags(t,
		"-name", "a", "-verbose", "-count=0x10", "-size", "-3", "-workers", "4", "-limit", "5",
		"-ratio", "0.5", "-timeout", "1s", "-tag", "a,b", "-tag", "c",
		"-label", "k=v=w,x", "-label", "l=", "-level", "debug",
		"-since", "2020-01-02T03:04:05Z", "-mode", "m", "-host", "h", "-host", "i",
		"-retry", "6", "-nick", "n", "-port", "8080", "-min-level", "info",
	)
	assert.NilError(t, err)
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

func TestFromFlagSetZeroValue(t *testing.T) {
	p, err := parseFlags(t, "-count=0", "-verbose=false", "-name=", "-tag=")
	assert.NilError(t, err)
	equal(t, p, model.FlagsPartial{
		Name:    und.Defined(""),
		Verbose: und.Defined(false),
		Count:   und.Defined(0),
		Tags:    und.Defined([]string{""}),
	})
}

// TestFromFlagSetReplacesHeld replaces the value a field held with what its
// flag was given, without writing to the held slice or map, and keeps the
// fields of the flags not given.
func TestFromFlagSetReplacesHeld(t *testing.T) {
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
	assert.NilError(t, p.FromFlagSet(fs, ""))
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

// TestFromFlagSetCopies reads one flag set twice into values that share
// neither a slice nor a map.
func TestFromFlagSetCopies(t *testing.T) {
	fs := newFlagSet()

	var a, b model.FlagsPartial
	a.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"-tag", "a", "-label", "k=v"}))
	assert.NilError(t, a.FromFlagSet(fs, ""))
	assert.NilError(t, b.FromFlagSet(fs, ""))

	a.Tags.Value()[0] = "changed"
	a.Labels.Value()["k"] = "changed"

	equal(t, b, model.FlagsPartial{
		Tags:   und.Defined([]string{"a"}),
		Labels: und.Defined(map[string]string{"k": "v"}),
	})
}

func TestFlagsPrefixTwice(t *testing.T) {
	fs := newFlagSet()

	// A flag of another owner need not hold a flag.Getter.
	fs.Func("other", "", func(string) error { return nil })

	var src, dest model.FlagsPartial
	src.RegisterFlags(fs, "src-")
	dest.RegisterFlags(fs, "dest-")
	assert.Assert(t, fs.Lookup("name") == nil)
	assert.NilError(t, fs.Parse([]string{
		"-src-tag", "a", "-dest-tag", "b", "-src-tag", "c", "-dest-verbose", "-other", "x",
	}))
	assert.NilError(t, src.FromFlagSet(fs, "src-"))
	assert.NilError(t, dest.FromFlagSet(fs, "dest-"))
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
		{"verbose", "maybe", "parse error"},
		{"count", "1.5", "parse error"},
		{"count", "9223372036854775808", "value out of range"},
		{"size", "x", "parse error"},
		{"workers", "-1", "parse error"},
		{"limit", "18446744073709551616", "value out of range"},
		{"ratio", "x", "parse error"},
		{"timeout", "1", "parse error"},
		{"label", "novalue", `"novalue" must be formatted as key=value`},
	} {
		t.Run(c.name+"="+c.arg, func(t *testing.T) {
			fs := newFlagSet()

			var p model.FlagsPartial
			p.RegisterFlags(fs, "src-")

			err := fs.Parse([]string{"-src-" + c.name + "=" + c.arg})
			assert.ErrorContains(t, err, "-src-"+c.name)
			assert.ErrorContains(t, err, c.want)
			assert.NilError(t, p.FromFlagSet(fs, "src-"))
			equal(t, p, model.FlagsPartial{})
		})
	}
}

func TestFromFlagSetTextError(t *testing.T) {
	_, err := parseFlags(t, "-level", "nope")
	assert.ErrorContains(t, err, "flag -level: ")
	assert.ErrorContains(t, err, `unknown level "nope"`)

	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "src-")
	assert.NilError(t, fs.Parse([]string{"-src-since", "today"}))
	assert.ErrorContains(t, p.FromFlagSet(fs, "src-"), "flag -src-since: ")
}

// TestFromFlagSetOtherType reads flags defined by something other than
// RegisterFlags.
func TestFromFlagSetOtherType(t *testing.T) {
	var p model.FlagsPartial

	typed := newFlagSet()
	typed.String("count", "", "")
	assert.NilError(t, typed.Parse([]string{"-count", "1"}))
	assert.Error(t, p.FromFlagSet(typed, ""), "flag -count: value has type string; want int")

	// The value of a flag of Func does not implement flag.Getter.
	noGetter := newFlagSet()
	noGetter.Func("tag", "", func(string) error { return nil })
	assert.NilError(t, noGetter.Parse([]string{"-tag", "a"}))
	assert.Error(t, p.FromFlagSet(noGetter, ""),
		"flag -tag: value has type flag.funcValue; want []string")

	equal(t, p, model.FlagsPartial{})
}

func TestRegisterFlagsPrintDefaults(t *testing.T) {
	fs := newFlagSet()

	var (
		p   model.FlagsPartial
		out strings.Builder
	)

	p.RegisterFlags(fs, "")
	fs.SetOutput(&out)
	fs.PrintDefaults()

	assert.Equal(t, out.String(), strings.TrimPrefix(`
  -count int
    	
  -host value
    	
  -label value
    	
  -level string
    	
  -limit uint
    	
  -min-level string
    	
  -mode string
    	
  -name string
    	the name
  -nick string
    	
  -port int
    	
  -ratio float
    	
  -retry int
    	
  -since string
    	
  -size int
    	
  -tag value
    	
  -timeout duration
    	time to wait
  -verbose
    	
  -workers uint
    	
`, "\n"))
}

// TestFlagSetVarString prints what the flags of a slice and a map were given.
func TestFlagSetVarString(t *testing.T) {
	fs := newFlagSet()

	var p model.FlagsPartial
	p.RegisterFlags(fs, "")
	assert.Equal(t, fs.Lookup("tag").Value.String(), "")
	assert.Equal(t, fs.Lookup("label").Value.String(), "")

	assert.NilError(
		t,
		fs.Parse([]string{"-tag", "a,b", "-tag", "c", "-label", "l=2", "-label", "k=1"}),
	)
	assert.Equal(t, fs.Lookup("tag").Value.String(), `["a,b" "c"]`)
	assert.Equal(t, fs.Lookup("label").Value.String(), `map["k":"1" "l":"2"]`)
}

// TestPflagIsNoPartialFlagSet keeps the claim of the package documentation
// that a flag set of pflag takes RegisterPFlags only.
func TestPflagIsNoPartialFlagSet(t *testing.T) {
	_, ok := any((*pflag.FlagSet)(nil)).(model.PartialFlagSet)
	assert.Assert(t, !ok)
}

// emptyFlagSet is one of the two pairs of flag methods on a flag set.
type emptyFlagSet struct {
	name  string
	parse func(p *model.EmptyFlagsPartial, prefix string, args ...string) error
}

// emptyFlagSets are the two pairs. Each parses args, spelled with --, which
// both flag packages take.
var emptyFlagSets = []emptyFlagSet{
	{"flag", func(p *model.EmptyFlagsPartial, prefix string, args ...string) error {
		fs := newFlagSet()
		p.RegisterFlags(fs, prefix)

		return errors.Join(fs.Parse(args), p.FromFlagSet(fs, prefix))
	}},
	{"pflag", func(p *model.EmptyFlagsPartial, prefix string, args ...string) error {
		fs := pflag.NewFlagSet("x", pflag.ContinueOnError)
		p.RegisterPFlags(fs, prefix)

		return errors.Join(fs.Parse(args), p.FromPFlagSet(fs, prefix))
	}},
}

func TestAllowEmpty(t *testing.T) {
	noValue := model.EmptyFlagsPartial{
		Name:  und.Defined("a"),
		Color: und.Defined("auto"),
		Jobs:  und.Defined(8),
		Size:  und.Defined(int64(16)),
		Depth: und.Defined(model.Depth(1)),
		Limit: und.Defined(uint64(2)),
		Ratio: und.Defined(0.5),
		Wait:  und.Defined(time.Second),
		Level: und.Defined(model.LogLevelDebug),
		Mode:  und.Defined(model.Mode("")),
		Nick:  und.Defined("n"),
	}

	cases := []struct {
		name, prefix string
		p            model.EmptyFlagsPartial
		args         []string
		want         model.EmptyFlagsPartial
	}{
		{
			name: "no value",
			args: []string{
				"--color", "--jobs", "--size", "--depth", "--limit", "--ratio", "--wait",
				"--level", "--mode", "--nick", "--name", "a",
			},
			want: noValue,
		},
		{
			name: "value",
			args: []string{
				"--color=always", "--jobs=3", "--size=-4", "--depth=5", "--limit=6", "--ratio=1.5",
				"--wait=2m", "--level=info", "--mode=fast", "--nick=", "--name=a",
			},
			want: model.EmptyFlagsPartial{
				Name:  und.Defined("a"),
				Color: und.Defined("always"),
				Jobs:  und.Defined(3),
				Size:  und.Defined(int64(-4)),
				Depth: und.Defined(model.Depth(5)),
				Limit: und.Defined(uint64(6)),
				Ratio: und.Defined(1.5),
				Wait:  und.Defined(2 * time.Minute),
				Level: und.Defined(model.LogLevelInfo),
				Mode:  und.Defined(model.Mode("fast")),
				Nick:  und.Defined(""),
			},
		},
		{
			name: "true stands for no value",
			args: []string{"--color=true"},
			want: model.EmptyFlagsPartial{Color: und.Defined("auto")},
		},
		{
			name: "last occurrence",
			args: []string{"--color=always", "--color"},
			want: model.EmptyFlagsPartial{Color: und.Defined("auto")},
		},
		{
			name:   "prefix",
			prefix: "src-",
			args:   []string{"--src-color", "--src-name", "a"},
			want:   model.EmptyFlagsPartial{Name: und.Defined("a"), Color: und.Defined("auto")},
		},
		{
			name: "held values kept",
			p:    model.EmptyFlagsPartial{Color: und.Defined("never"), Jobs: und.Defined(1)},
			args: []string{"--jobs"},
			want: model.EmptyFlagsPartial{Color: und.Defined("never"), Jobs: und.Defined(8)},
		},
	}
	for _, set := range emptyFlagSets {
		for _, c := range cases {
			t.Run(set.name+"/"+c.name, func(t *testing.T) {
				p := c.p
				assert.NilError(t, set.parse(&p, c.prefix, c.args...))
				equal(t, p, c.want)
			})
		}
	}
}

func TestAllowEmptyParseError(t *testing.T) {
	for _, set := range emptyFlagSets {
		for _, c := range []struct{ arg, want string }{
			{"jobs=x", "invalid syntax"},
			{"jobs=9223372036854775808", "value out of range"},
			{"depth=-1", "invalid syntax"},
			{"wait=1", "missing unit"},
			{"level=nope", `unknown level "nope"`},
		} {
			t.Run(set.name+"/"+c.arg, func(t *testing.T) {
				var p model.EmptyFlagsPartial

				err := set.parse(&p, "", "--"+c.arg)
				assert.ErrorContains(t, err, c.want)
				equal(t, p, model.EmptyFlagsPartial{})
			})
		}
	}
}

// TestAllowEmptyFollowingArg leaves the arg after a flag with allow_empty to
// the command.
func TestAllowEmptyFollowingArg(t *testing.T) {
	var p model.EmptyFlagsPartial

	fs := newFlagSet()
	p.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"-color", "always"}))
	equal(t, p, model.EmptyFlagsPartial{Color: und.Defined("auto")})
	assert.DeepEqual(t, fs.Args(), []string{"always"})

	pfs := pflag.NewFlagSet("x", pflag.ContinueOnError)
	p = model.EmptyFlagsPartial{}
	p.RegisterPFlags(pfs, "")
	assert.NilError(t, pfs.Parse([]string{"--color", "always"}))
	equal(t, p, model.EmptyFlagsPartial{Color: und.Defined("auto")})
	assert.DeepEqual(t, pfs.Args(), []string{"always"})
}

func TestAllowEmptyShorthand(t *testing.T) {
	fs := pflag.NewFlagSet("x", pflag.ContinueOnError)

	var p model.EmptyFlagsPartial
	p.RegisterPFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"-cj=3", "-l", "-n", "a"}))
	assert.NilError(t, p.FromPFlagSet(fs, ""))
	equal(t, p, model.EmptyFlagsPartial{
		Name:  und.Defined("a"),
		Color: und.Defined("auto"),
		Jobs:  und.Defined(3),
		Level: und.Defined(model.LogLevelDebug),
	})

	prefixed := pflag.NewFlagSet("x", pflag.ContinueOnError)
	p.RegisterPFlags(prefixed, "src-")
	assert.Assert(t, prefixed.ShorthandLookup("c") == nil)
}

// TestAllowEmptyOtherReceiver reads the flags back into another value than
// the one registered, which gets the ordinary flags only.
func TestAllowEmptyOtherReceiver(t *testing.T) {
	fs := newFlagSet()

	var registered, read model.EmptyFlagsPartial
	registered.RegisterFlags(fs, "")
	assert.NilError(t, fs.Parse([]string{"-color", "-name", "a"}))
	assert.NilError(t, read.FromFlagSet(fs, ""))
	equal(t, registered, model.EmptyFlagsPartial{Color: und.Defined("auto")})
	equal(t, read, model.EmptyFlagsPartial{Name: und.Defined("a")})
}
