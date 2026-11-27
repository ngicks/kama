package validator

import (
	"context"
	"errors"
	"fmt"
	"go/types"
	"io/fs"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ngicks/opiter"
	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/generator/genext"
	"github.com/ngicks/kama/kamalib/generator/utils/base"
	"github.com/ngicks/kama/kamalib/generator/validator/ext"
	"github.com/ngicks/kama/kamalib/pkg/dircmnt/expr"
	"github.com/ngicks/kama/kamalib/pkg/fileloader"
	"github.com/ngicks/kama/kamalib/workflow"

	// The built-in validators and the type support of
	// github.com/ngicks/option register themselves into the default
	// registry of package ext.
	_ "github.com/ngicks/kama/kamalib/generator/genext/opt"
	_ "github.com/ngicks/kama/kamalib/generator/genext/std"
	_ "github.com/ngicks/kama/kamalib/generator/validator/ext/basic"
)

// GeneratorId identifies the generator. Its name is the directive
// //kama:validate, and init registers it with base.MustRegister.
func GeneratorId() base.Id { return base.Id{Namespace: "kama", Name: "validate"} }

// naming names the files the generator writes.
var naming = GeneratorId().Naming()

// HelpersFile is the name of the file declaring the helpers the generated
// files of a package call. An external test package takes the name with
// the _test suffix, as base.PackageFile gives it.
const HelpersFile = "zz_gen.helper.kama_validate.go"

// helperKind is the kind of the files declaring helpers, as their names
// spell it.
const helperKind = "helper"

func init() { base.MustRegister(GeneratorId()) }

var (
	// ErrDirective reports a //kama:validate directive or an option file
	// entry with unknown args, an unknown validator, or one in a place it
	// cannot apply to.
	ErrDirective = errors.New("validator: invalid directive")
	// ErrUnsupported reports a type the generator cannot give a Validate, a
	// validator applied to a type it cannot handle, and an implementor whose
	// Validate generated code cannot call.
	ErrUnsupported = errors.New("validator: unsupported type")
	// ErrHook reports a field hook a Validate would call that is missing or
	// has the wrong signature.
	ErrHook = errors.New("validator: invalid hook")
	// ErrConflict reports a name the generated declarations would collide
	// with or shadow, and a validator registered under a word of
	// //kama:validate that names no validator.
	ErrConflict = errors.New("validator: name conflict")
	// ErrOptionFile reports an option file that cannot be loaded or does
	// not decode. It wraps the error of genopt too.
	ErrOptionFile = errors.New("validator: invalid option file")
	// ErrStale reports a file of a loaded package that carries the marker of
	// the generator but that the run did not produce. It is a warning.
	ErrStale = base.ErrStale
)

// Options configures Generate.
type Options struct {
	// Registry holds the validators directives name. It is
	// ext.DefaultRegistry() when nil.
	Registry *ext.Registry
	// ExtensionFiles name the text extension files describing type
	// supports, as genext.LoadText reads them, relative to the root of
	// base.Env.Out. Their supports answer before those of Registry.
	ExtensionFiles []fileloader.PathInput
}

// WithDefaults returns o with empty fields set to their defaults.
func (o Options) WithDefaults() Options {
	if o.Registry == nil {
		o.Registry = ext.DefaultRegistry()
	}

	return o
}

// Generator generates the Validate methods of the targets of the packages
// of its Input.
func Generator() base.Generator[Input] {
	return base.Generator[Input]{Id: GeneratorId(), Generate: Generate}
}

// Input is the input of a run of Generator.
type Input = base.Input[Options, PackageOptions, TypeOptions, FieldOptions]

// Generate yields the Validate methods of the targets in the packages of
// in, one file per source file declaring targets, and the helpers files of
// each package holding targets.
//
// An error in the files of one package does not stop the files of the
// other packages.
func Generate(_ context.Context, env base.Env, in Input) iter.Seq2[base.Output, error] {
	return func(yield func(base.Output, error) bool) {
		opts, warnings, err := withExtensions(in.Options.WithDefaults(), env.Out, in.Packages)
		if err != nil {
			yield(nil, err)
			return
		}

		for _, w := range warnings {
			if env.Reporter != nil {
				env.Reporter.Warn(w)
			}
		}

		if err := reservedNames(opts.Registry); err != nil {
			yield(nil, err)
			return
		}

		// A SourceProc has warned about the errors already. A caller driving
		// Generate itself gets the strict default of Env.
		if err := base.CheckPackages(
			GeneratorId(),
			in.Packages,
			env.AllowTypeErrors,
			nil,
		); err != nil {
			yield(nil, err)
			return
		}

		sel, err := selectTargets(in.Packages, opts, env.Registry, in.Loaded)
		if err != nil {
			yield(nil, err)
			return
		}

		// The packages may hold type errors under allow_type_errors. A field
		// whose type did not resolve must fail the run, not reach the output.
		if err := base.CheckTargets(sel.targets()); err != nil {
			yield(nil, fmt.Errorf("validator: %w", err))
			return
		}

		sel.warn = onceWarn(env.Reporter)

		byPkg := map[string][]string{}
		pkgOf := map[string]*packages.Package{}

		for n := range sel.targets() {
			name := n.Filename()
			if !slices.Contains(byPkg[n.Id.PackagePath], name) {
				byPkg[n.Id.PackagePath] = append(byPkg[n.Id.PackagePath], name)
			}

			pkgOf[n.Id.PackagePath] = n.Detail.Pkg
		}

		for _, pkgPath := range slices.Sorted(maps.Keys(byPkg)) {
			files, err := renderPackage(
				sel,
				pkgOf[pkgPath],
				slices.Sorted(slices.Values(byPkg[pkgPath])),
			)
			if err != nil {
				if !yield(nil, err) {
					return
				}

				continue
			}

			for _, c := range files {
				rel, err := in.Rel(c.Path)
				if err != nil {
					if !yield(nil, fmt.Errorf("validator: %w", err)) {
						return
					}

					continue
				}

				c.Path, c.Params = rel, in.Loaded.HeaderParams(pkgPath)
				if !yield(c, nil) {
					return
				}
			}
		}
	}
}

// withExtensions returns opts with a clone of its registry putting the type
// supports of its extension files, read from fsys, before the others. A
// type a loaded package reaches that a file does not resolve is an error.
func withExtensions(
	opts Options,
	fsys fs.FS,
	pkgs []*packages.Package,
) (Options, []error, error) {
	if len(opts.ExtensionFiles) == 0 {
		return opts, nil, nil
	}

	if fsys == nil {
		return opts, nil, errors.New(
			"validator: extension files need base.Env.Out to read them from",
		)
	}

	var docs []genext.TextDocument

	for i, in := range opts.ExtensionFiles {
		in, err := in.Normalize()
		if err != nil {
			return opts, nil, fmt.Errorf("validator: extension_files.%d: %w", i, err)
		}

		var data any

		name, err := fileloader.Load(fsys, in, &data)
		if err != nil {
			return opts, nil, fmt.Errorf("validator: extension_files.%d: %w", i, err)
		}

		docs = append(docs, genext.TextDocument{Name: name, Data: data})
	}

	supports, warnings, err := genext.LoadText(docs)
	if err != nil {
		return opts, warnings, fmt.Errorf("validator: %w", err)
	}

	err = genext.CheckText(
		slices.Values(supports),
		opiter.SlicesValues(pkgs).
			Map(func(p *packages.Package) *types.Package { return p.Types }).
			CollectSlice(),
	)
	if err != nil {
		return opts, warnings, fmt.Errorf("validator: %w", err)
	}

	opts.Registry = opts.Registry.Clone()
	opts.Registry.PrependTypeSupports(supports...)

	return opts, warnings, nil
}

// onceWarn returns the function reporting a warning to r once. A rule is
// parsed once for each method generated for its type, which would repeat
// its warnings.
func onceWarn(r workflow.Reporter) func(w error) {
	if r == nil {
		return nil
	}

	var (
		mu   sync.Mutex
		seen = map[string]bool{}
	)

	return func(w error) {
		mu.Lock()
		defer mu.Unlock()

		if !seen[w.Error()] {
			seen[w.Error()] = true
			r.Warn(w)
		}
	}
}

// reservedNames reports the validators of reg named by a word of
// //kama:validate that names no validator.
func reservedNames(reg *ext.Registry) error {
	reserved := opiter.SlicesValues(reg.Names()).
		Filter(func(name string) bool { return slices.Contains(ext.ItemWords, name) }).
		CollectSlice()

	unnamed := opiter.SlicesValues(reg.Names()).
		Filter(func(name string) bool { return !expr.IsName(name) }).
		CollectSlice()

	var errs []error

	if len(reserved) > 0 {
		errs = append(errs, fmt.Errorf(
			"%w: validators registered as %s; %s name no validator",
			ErrConflict, strings.Join(reserved, ", "), strings.Join(ext.ItemWords, ", "),
		))
	}

	if len(unnamed) > 0 {
		errs = append(errs, fmt.Errorf(
			"%w: validators registered as %s, which a directive cannot spell as a name",
			ErrConflict, strings.Join(unnamed, ", "),
		))
	}

	return errors.Join(errs...)
}
