package partial

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/ngicks/option/und"

	"github.com/ngicks/kama/kamalib/generator/zz_util/base"
	"github.com/ngicks/kama/kamalib/generator/zz_util/genopt"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
	"github.com/ngicks/kama/kamalib/pkg/fileloader"
	"github.com/ngicks/kama/kamalib/pkg/unknownkey"
)

// OptionFileVersion is the only version of the option file format.
const OptionFileVersion = 1

// LoadedOptions are the options of Generate. The Loader of NewLoader loads
// them.
type LoadedOptions = genopt.Loaded[PackageOptions, TypeOptions, FieldOptions]

// NewLoader returns the loader of the options of the generator. optionFile
// finds the central option files relative to the root; none are read when
// it is nil. A package without //kama:option-file partial=<path> reads
// kama_partial.toml, .yaml, .yml or .json in its directory, the first one
// present in that order.
func NewLoader(
	optionFile fileloader.Input,
) genopt.Loader[PackageOptions, TypeOptions, FieldOptions] {
	return base.NewOptionLoader[PackageOptions, TypeOptions, FieldOptions](
		GeneratorId(), OptionFileVersion, optionFile,
	)
}

// PackageOptions are the options of a package, from the package entry of an
// option file or from the free-floating directives of a file.
type PackageOptions struct {
	// AllTypes stands for //kama:partial package.
	AllTypes bool `json:"all_types"`
	// Unknown captures the keys of an option file entry that name no option.
	Unknown map[string]any `json:",embed"`
	// file stands for //kama:partial file, which option files lack.
	file bool
}

// UnknownKeys returns the keys of the option file entry that name no
// option.
func (o *PackageOptions) UnknownKeys() [][]string { return unknownkey.Paths(o.Unknown) }

// UnmarshalExpr decodes a directive in a free-floating comment.
func (o *PackageOptions) UnmarshalExpr(src genopt.Source, sub string, args []expr.Arg) error {
	switch sub {
	case "":
	case "merge", "flag":
		return fmt.Errorf(
			"%w: %s: //kama:partial:%s applies to struct fields only", ErrDirective, src.Pos, sub,
		)
	case "fieldmask":
		return fmt.Errorf(
			"%w: %s: //kama:partial:fieldmask applies to types and struct fields only",
			ErrDirective, src.Pos,
		)
	default:
		return unknownDirective(src, sub)
	}

	if len(args) == 0 {
		return fmt.Errorf(
			"%w: %s: no args on a free-floating comment; want file or package",
			ErrDirective, src.Pos,
		)
	}

	for _, a := range args {
		switch w, _ := genopt.Word(a); w {
		case "file":
			o.file = true
		case "package":
			o.AllTypes = true
		default:
			return fmt.Errorf(
				"%w: %s: unknown arg %s at %s on a free-floating comment; want file or package",
				ErrDirective, src.Pos, a, at(a),
			)
		}
	}

	return nil
}

// TypeOptions are the options of a type.
type TypeOptions struct {
	// Ignore stands for //kama:partial ignore.
	Ignore bool `json:"ignore"`
	// FieldMask stands for //kama:partial:fieldmask on the type.
	FieldMask bool `json:"fieldmask"`
	// Unknown captures the keys of an option file entry that name no option.
	Unknown map[string]any `json:",embed"`
	// marked stands for //kama:partial, or for an option file entry of the
	// type without ignore.
	marked bool
	// markSrc locates marked or Ignore, and maskSrc FieldMask.
	markSrc, maskSrc optionSource
}

// UnmarshalExpr decodes a directive on a type or a type group.
func (o *TypeOptions) UnmarshalExpr(src genopt.Source, sub string, args []expr.Arg) error {
	target := src.Target.Describe()

	switch sub {
	case "":
		switch {
		case len(args) == 0:
			o.marked = true
		case len(args) == 1 && isWord(args[0], "ignore"):
			o.Ignore = true
		default:
			return fmt.Errorf(
				"%w: %s: unknown args %q at %s on %s; want none or ignore",
				ErrDirective, src.Pos, expr.Print(args), at(args[0]), target,
			)
		}

		o.markSrc = optionSource{src: src}
	case "fieldmask":
		if len(args) > 0 {
			return fmt.Errorf(
				"%w: %s: unknown arg %s at %s of //kama:partial:fieldmask on %s; want none",
				ErrDirective, src.Pos, args[0], at(args[0]), target,
			)
		}

		o.FieldMask = true
		o.maskSrc = optionSource{src: src, sub: "fieldmask"}
	case "merge", "flag":
		return fmt.Errorf(
			"%w: %s: //kama:partial:%s applies to struct fields only", ErrDirective, src.Pos, sub,
		)
	default:
		return unknownDirective(src, sub)
	}

	return nil
}

// SetSource records src, the option file entry of the type. Listing a type
// marks it unless Ignore is set.
func (o *TypeOptions) SetSource(src genopt.Source) {
	o.marked = !o.Ignore
	o.markSrc = optionSource{src: src}

	if o.Ignore {
		o.markSrc.keys = []string{"ignore"}
	}

	if o.FieldMask {
		o.maskSrc = optionSource{src: src, sub: "fieldmask"}
	}
}

// UnknownKeys returns the keys of the option file entry that name no
// option.
func (o *TypeOptions) UnknownKeys() [][]string { return unknownkey.Paths(o.Unknown) }

// FieldOptions are the options of a struct field.
type FieldOptions struct {
	// Merge stands for //kama:partial:merge. Empty sets no strategy.
	Merge string `json:"merge"`
	// Flag stands for //kama:partial:flag, or for none when nil.
	Flag *FlagOptions `json:"flag"`
	// FieldMask stands for //kama:partial:fieldmask on the field, or for
	// none when nil.
	FieldMask *FieldMaskOptions `json:"fieldmask"`
	// Unknown captures the keys of an option file entry that name no option.
	Unknown map[string]any `json:",embed"`
	// mergeSrc, flagSrc and maskSrc locate Merge, Flag and FieldMask.
	mergeSrc, flagSrc, maskSrc optionSource
}

// UnmarshalExpr decodes a directive on a field.
func (o *FieldOptions) UnmarshalExpr(src genopt.Source, sub string, args []expr.Arg) error {
	field := src.Target.FieldName()

	switch sub {
	case "":
		return fmt.Errorf(
			"%w: %s: //kama:partial on field %s; mark the type instead",
			ErrDirective,
			src.Pos,
			field,
		)
	case "merge":
		w, ok := "", len(args) == 1
		if ok {
			w, ok = genopt.Word(args[0])
		}

		if !ok {
			return fmt.Errorf(
				"%w: %s: args %q of //kama:partial:merge on field %s; want one strategy",
				ErrDirective, src.Pos, expr.Print(args), field,
			)
		}

		o.Merge = w
		o.mergeSrc = optionSource{src: src, sub: "merge"}
	case "flag":
		f, err := flagFromItems(args)
		if err != nil {
			return fmt.Errorf(
				"%w: %s: //kama:partial:flag on field %s: %w", ErrDirective, src.Pos, field, err,
			)
		}

		o.Flag = &FlagOptions{
			Name:       f.name,
			Short:      f.short,
			Usage:      f.usage,
			AllowEmpty: f.allowEmpty,
		}
		o.flagSrc = optionSource{src: src, sub: "flag"}
	case "fieldmask":
		kv, err := keywordStrings(args)
		if err == nil {
			_, err = maskNameFromArgs(kv)
		}

		if err != nil {
			return fmt.Errorf(
				"%w: %s: //kama:partial:fieldmask on field %s: %w",
				ErrDirective,
				src.Pos,
				field,
				err,
			)
		}

		o.FieldMask = &FieldMaskOptions{Name: kv["name"]}
		o.maskSrc = optionSource{src: src, sub: "fieldmask"}
	default:
		return unknownDirective(src, sub)
	}

	return nil
}

// keywordStrings returns the keyword items of args keyed by name. Every
// item is a keyword item holding a string, given once.
func keywordStrings(args []expr.Arg) (map[string]string, error) {
	out := make(map[string]string, len(args))

	for _, a := range args {
		if a.Name == "" {
			return nil, fmt.Errorf("arg %s at %s; want name=\"<text>\"", a, at(a))
		}

		// expr.Parse rejects a keyword given twice on one line only, and
		// the lines of a directive are parsed one by one.
		if _, ok := out[a.Name]; ok {
			return nil, fmt.Errorf("duplicate name %q at %s", a.Name, at(a))
		}

		v, err := genopt.KeywordString(a)
		if err != nil {
			return nil, fmt.Errorf("arg at %s: %w", at(a), err)
		}

		out[a.Name] = v
	}

	return out, nil
}

func isWord(a expr.Arg, word string) bool {
	w, ok := genopt.Word(a)
	return ok && w == word
}

// at spells the position of a inside its directive as line:column.
func at(a expr.Arg) string { return fmt.Sprintf("%d:%d", a.Start.Line, a.Start.Column) }

// UnmarshalJSONFrom decodes a field entry of an option file. A YAML key
// without value, as in flag: or fieldmask:, decodes to null, which would
// leave Flag or FieldMask nil. It stands for the directive without args, so
// it sets the zero options, whose missing name is then reported.
func (o *FieldOptions) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	val, err := dec.ReadValue()
	if err != nil {
		return err
	}

	// fields is FieldOptions without its methods.
	type fields FieldOptions

	var v fields
	if err := json.Unmarshal(val, &v, dec.Options()); err != nil {
		return err
	}

	var raw map[string]jsontext.Value
	if err := json.Unmarshal(val, &raw); err != nil {
		return err
	}

	if string(raw["flag"]) == "null" {
		v.Flag = &FlagOptions{}
	}

	if string(raw["fieldmask"]) == "null" {
		v.FieldMask = &FieldMaskOptions{}
	}

	*o = FieldOptions(v)

	return nil
}

// SetSource records src, the option file entry of the field.
func (o *FieldOptions) SetSource(src genopt.Source) {
	if o.Merge != "" {
		o.mergeSrc = optionSource{src: src, sub: "merge"}
	}

	if o.Flag != nil {
		o.flagSrc = optionSource{src: src, sub: "flag"}
	}

	if o.FieldMask != nil {
		o.maskSrc = optionSource{src: src, sub: "fieldmask"}
	}
}

// UnknownKeys returns the keys of the option file entry that name no
// option, those of flag and fieldmask included.
func (o *FieldOptions) UnknownKeys() [][]string {
	keys := unknownkey.Paths(o.Unknown)
	if o.Flag != nil {
		keys = append(keys, unknownkey.Paths(o.Flag.Unknown, "flag")...)
	}

	if o.FieldMask != nil {
		keys = append(keys, unknownkey.Paths(o.FieldMask.Unknown, "fieldmask")...)
	}

	return keys
}

// FieldMaskOptions are the args of //kama:partial:fieldmask on a field.
type FieldMaskOptions struct {
	Name string `json:"name"`
	// Unknown captures the keys of an option file entry that name no arg.
	Unknown map[string]any `json:",embed"`
}

// FlagOptions are the args of //kama:partial:flag. An empty Short sets no
// shorthand.
type FlagOptions struct {
	Name  string `json:"name"`
	Short string `json:"short"`
	Usage string `json:"usage"`
	// AllowEmpty is the text the flag stands for when it is given without a
	// value. The flag needs a value when it is nil.
	AllowEmpty *string `json:"allow_empty"`
	// Unknown captures the keys of an option file entry that name no arg.
	Unknown map[string]any `json:",embed"`
}

// UnmarshalJSONFrom decodes a flag entry of an option file. The directive
// rejects an empty short="", and FlagOptions cannot tell an empty Short from
// none, so an empty short is rejected here. A null allow_empty, as the YAML
// key without value decodes to, is rejected too: it would drop the option
// where the empty text may be meant.
func (o *FlagOptions) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v struct {
		Name       string          `json:"name"`
		Short      *string         `json:"short"`
		Usage      string          `json:"usage"`
		AllowEmpty und.Und[string] `json:"allow_empty"`
		Unknown    map[string]any  `json:",embed"`
	}
	if err := json.UnmarshalDecode(dec, &v); err != nil {
		return err
	}

	if v.Short != nil && *v.Short == "" {
		return errors.New("empty shorthand; omit short or give one character")
	}

	if v.AllowEmpty.IsNull() {
		return errors.New(`null allow_empty; omit it or give a text, as in allow_empty: ""`)
	}

	*o = FlagOptions{Name: v.Name, Usage: v.Usage, Unknown: v.Unknown}
	if v.AllowEmpty.IsDefined() {
		o.AllowEmpty = new(v.AllowEmpty.Value())
	}

	if v.Short != nil {
		o.Short = *v.Short
	}

	return nil
}

// optionSource locates one option for error messages.
type optionSource struct {
	src genopt.Source
	// sub is the name of the directive after //kama:partial:, or empty for
	// //kama:partial itself.
	sub string
	// keys are the keys below the entry of src that the option is spelled
	// with in an option file. sub is the key when keys is nil.
	keys []string
}

// origin locates o: the position of a directive, or the option file and
// the key path of its entry.
func (o optionSource) origin() string { return o.src.Origin(o.sub, o.keys) }

// spelling names the option o sets as its source spells it.
func (o optionSource) spelling() string {
	return o.src.Spelling(GeneratorId().Namespace, GeneratorId().Name, ":", o.sub)
}

func unknownDirective(src genopt.Source, sub string) error {
	return fmt.Errorf(
		"%w: %s: unknown directive %s:%s", ErrDirective, src.Pos, GeneratorId().Directive(), sub,
	)
}

// loadError marks err, an error of a Loader, with the errors of this
// package matching the errors of genopt it wraps.
func loadError(err error) error { return genopt.WrapLoadError(err, ErrOptionFile, ErrDirective) }
