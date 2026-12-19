package kama

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamalib/pkg/fileloader"
)

const (
	// ENV_KAMA_CONF names the config-file-path override read by configPath.
	// It is the one variable read by hand: the path is needed before the
	// file is read and is not a Config field. Every other variable lives in
	// the env and envPrefix tags of Config.
	ENV_KAMA_CONF = "KAMA_CONF"

	// EnvPrefix is prepended to every tag-declared variable, yielding
	// KAMA_RUN_SPEC, KAMA_VER_ID and so on.
	EnvPrefix = "KAMA_"

	// defaultConfigDir is the directory under os.UserConfigDir() holding the
	// default config file.
	defaultConfigDir = "kama"
)

// ErrUnknownKey is wrapped by the warning about a key of the config file
// that names no field.
var ErrUnknownKey = errors.New("kama: unknown config key")

// Config is the configuration of kama after every layer is applied:
// defaults < config file < environment < explicitly set flags.
//
// The partial generator of kamalib derives ConfigPartial from it. Every
// layer decodes into a ConfigPartial and merges through it. The env and envPrefix tags
// name the variables of the environment layer.
//
//kama:partial
//kama:fieldtree config
type Config struct {
	// Run configures run.
	Run RunConfig `json:"run" yaml:"run" envPrefix:"RUN_"`
	// Ver configures ver.
	Ver VerConfig `json:"ver" yaml:"ver" envPrefix:"VER_"`
	// Unknown captures the keys of a config file that name no field.
	Unknown map[string]any `json:",embed" yaml:"-"`
}

// RunConfig configures the run subcommand.
type RunConfig struct {
	// Spec is the spec run reads without an argument.
	Spec string `json:"spec" yaml:"spec" env:"SPEC"`
	// AllowTypeErrors sets allow_type_errors in the defaults of the spec.
	//
	//kama:partial:flag name="allow-type-errors", usage="run steps on packages with type errors"
	AllowTypeErrors bool `json:"allow_type_errors" yaml:"allow_type_errors" env:"ALLOW_TYPE_ERRORS"`
	// Unknown captures the keys of a config file that name no field.
	Unknown map[string]any `json:",embed" yaml:"-"`
}

// VerConfig configures the ver subcommands.
type VerConfig struct {
	// Id is the textmod id tagging the version.
	//
	//kama:partial:flag name="id", usage="textmod id tagging the version (default libver)"
	Id string `json:"id" yaml:"id" env:"ID"`
	// DevelSuffix is the pre-release of a devel version.
	//
	//kama:partial:flag name="devel-suffix", usage="pre-release of a devel version (default devel)"
	DevelSuffix string `json:"devel_suffix" yaml:"devel_suffix" env:"DEVEL_SUFFIX"`
	// Remote is the git remote pushed to.
	//
	//kama:partial:flag name="remote", usage="git remote to push to (default origin)"
	Remote string `json:"remote" yaml:"remote" env:"REMOTE"`
	// SkipPush keeps commits and tags local.
	//
	//kama:partial:flag name="skip-push", usage="commit and tag locally but do not push"
	SkipPush bool `json:"skip_push" yaml:"skip_push" env:"SKIP_PUSH"`
	// Exclude lists path.Match patterns over module directories, slash
	// separated and relative to the base directory. A pattern matches the
	// whole directory. The environment takes them comma separated.
	//
	//kama:partial:flag name="exclude", usage="exclude modules whose directory matches the pattern"
	Exclude []string `json:"exclude" yaml:"exclude" env:"EXCLUDE"`
	// Unknown captures the keys of a config file that name no field.
	Unknown map[string]any `json:",embed" yaml:"-"`
}

// DefaultConfig is the lowest layer.
func DefaultConfig() Config {
	return Config{
		Run: RunConfig{Spec: "kama.yaml"},
		Ver: VerConfig{
			Id:          "libver",
			DevelSuffix: "devel",
			Remote:      "origin",
		},
	}
}

// LoadConfigOption configures LoadConfig.
type LoadConfigOption struct {
	// Path is the config file. Empty means $KAMA_CONF, else config.yaml,
	// config.yml or config.json, the first present, under
	// os.UserConfigDir()/kama.
	Path string
	// Flags is the layer of the explicitly set flags.
	Flags ConfigPartial
	// LookupEnv reads the environment. It is os.LookupEnv when nil.
	LookupEnv func(key string) (string, bool)
}

// LoadConfig merges defaults < config file < environment < opt.Flags
// through ConfigPartial.Merge. An absent config file is no error. It
// returns a warning wrapping ErrUnknownKey for each key of the file that
// names no field.
func LoadConfig(opt LoadConfigOption) (Config, []error, error) {
	lookup := opt.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}

	path, err := configPath(opt.Path, lookup)
	if err != nil {
		return Config{}, nil, err
	}

	file, warnings, err := readConfigFile(path)
	if err != nil {
		return Config{}, nil, err
	}

	env, err := readConfigEnv(lookup)
	if err != nil {
		return Config{}, nil, err
	}

	var base ConfigPartial
	base.FromValue(DefaultConfig())

	cfg := base.Merge(file).Merge(env).Merge(opt.Flags).ToValue()

	// The unknown keys are reported below; the resolved config does not
	// carry them on.
	cfg.Unknown, cfg.Run.Unknown, cfg.Ver.Unknown = nil, nil, nil

	return cfg, warnings, nil
}

func unknownKeys(path string, p ConfigPartial) []error {
	return opiter.SlicesValues(p.UnknownKeys()).
		Map(func(k []string) error {
			return fmt.Errorf("%w: %s: %s", ErrUnknownKey, path, strings.Join(k, "."))
		}).
		CollectSlice()
}

// readConfigFile decodes the file at path into a fresh ConfigPartial and
// returns a warning for each key that names no field. Every format is
// decoded into plain values first and then into the partial with
// encoding/json/v2. The json tags name the keys of each format. An absent
// file gives the zero partial.
//
// A null value counts as absent and keeps the lower layer. A YAML key without
// a value is null, as is a section whose keys are all commented out. The
// recursive merge of ConfigPartial replaces a section with a null one, which
// would drop the defaults of the whole section.
func readConfigFile(path string) (ConfigPartial, []error, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return ConfigPartial{}, nil, nil
	}

	dir, file := filepath.Split(path)
	if dir == "" {
		dir = "."
	}

	var raw any
	if err := fileloader.LoadFile(os.DirFS(dir), file, &raw); err != nil {
		return ConfigPartial{}, nil, fmt.Errorf("read config: %w", err)
	}

	// The unknown keys are read from the file as written, so that a
	// misspelled key without a value is warned about too.
	withNulls, err := decodeConfigPartial(raw)
	if err != nil {
		return ConfigPartial{}, nil, fmt.Errorf("parse config %q: %w", path, err)
	}

	p, err := decodeConfigPartial(dropNulls(raw))
	if err != nil {
		return ConfigPartial{}, nil, fmt.Errorf("parse config %q: %w", path, err)
	}

	return p, unknownKeys(path, withNulls), nil
}

func decodeConfigPartial(raw any) (ConfigPartial, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return ConfigPartial{}, err
	}

	var p ConfigPartial
	if err := json.Unmarshal(b, &p); err != nil {
		return ConfigPartial{}, err
	}

	return p, nil
}

// dropNulls returns v without the null members of its objects, at every
// depth. It writes to no map of v.
func dropNulls(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}

	out := make(map[string]any, len(m))

	for k, e := range m {
		if e != nil {
			out[k] = dropNulls(e)
		}
	}

	return out
}

// readConfigEnv builds the environment layer. It walks the env and envPrefix
// tags of Config, collects the present variables under their json keys and
// decodes them into a ConfigPartial. The layer goes through the decoder of
// the file.
func readConfigEnv(lookup func(string) (string, bool)) (ConfigPartial, error) {
	values, err := envValues(reflect.TypeFor[Config](), EnvPrefix, lookup)
	if err != nil {
		return ConfigPartial{}, err
	}

	b, err := json.Marshal(values)
	if err != nil {
		return ConfigPartial{}, err
	}

	var p ConfigPartial
	if err := json.Unmarshal(b, &p); err != nil {
		return ConfigPartial{}, err
	}

	return p, nil
}

func envValues(
	t reflect.Type,
	prefix string,
	lookup func(string) (string, bool),
) (map[string]any, error) {
	out := map[string]any{}

	for f := range t.Fields() {
		key, _, _ := strings.Cut(f.Tag.Get("json"), ",")

		if sub, ok := f.Tag.Lookup("envPrefix"); ok {
			values, err := envValues(f.Type, prefix+sub, lookup)
			if err != nil {
				return nil, err
			}

			if len(values) > 0 {
				out[key] = values
			}

			continue
		}

		name, ok := f.Tag.Lookup("env")
		if !ok {
			continue
		}

		v, ok := lookup(prefix + name)
		if !ok {
			continue
		}

		switch f.Type.Kind() {
		case reflect.String:
			out[key] = v
		case reflect.Bool:
			b, err := strconv.ParseBool(v)
			if err != nil {
				return nil, fmt.Errorf("%s%s: %w", prefix, name, err)
			}

			out[key] = b
		case reflect.Slice:
			if f.Type.Elem().Kind() != reflect.String {
				return nil, fmt.Errorf("%s%s: no parser for %s", prefix, name, f.Type)
			}

			out[key] = opiter.StringsSplitSeq(v, ",").
				Filter(func(s string) bool { return s != "" }).
				CollectSlice()
		default:
			return nil, fmt.Errorf("%s%s: no parser for %s", prefix, name, f.Type)
		}
	}

	return out, nil
}

// configPath resolves the config file: flagPath, else $KAMA_CONF, else the
// first of config.yaml, config.yml and config.json present under
// os.UserConfigDir()/kama. YAML wins, and only one file is ever read.
func configPath(flagPath string, lookup func(string) (string, bool)) (string, error) {
	if flagPath != "" {
		return flagPath, nil
	}

	if p, ok := lookup(ENV_KAMA_CONF); ok && p != "" {
		return p, nil
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}

	base := filepath.Join(dir, defaultConfigDir)
	for _, name := range []string{"config.yaml", "config.yml", "config.json"} {
		p := filepath.Join(base, name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}

	return filepath.Join(base, "config.json"), nil
}
