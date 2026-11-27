package workflow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
)

var ErrInvalidProc = errors.New("workflow: invalid proc")

// Proc is one step of a graph. A kind of step is registered under a name
// as a constructor, and Build constructs one Proc per step. The graph keeps
// the Proc as long as the graph lives, longer than a run. Each run
// instantiates the Proc once, and the instance is dropped when the run is
// done. State that outlives a run, such as the result of the last run that
// Go code around the graph reads, lives on the Proc behind getter methods.
// State tied to one run lives on the instance. The package doc tells more.
//
// An instance returned by Instantiate has, besides Run, four methods whose
// types are concrete per proc, so they cannot be part of the Instance
// interface:
//
//	Param(p P) error
//	In(in1 I1, ..., inN IN)
//	Out(out1 O1, ..., outM OM)
//	AsInput() A
//
// P is ParamType, I1 to IN are InTypes, O1 to OM are OutTypes and A is
// AsInputType. Param, In and Out are mandatory. Param takes no argument when
// ParamType is nil, and In and Out take none when their type lists are
// empty. AsInput may be omitted when AsInputType is nil.
//
// The executor calls these methods through reflection, in this order:
//
//   - Param with the step's param decoded into P.
//   - In with the AsInput values of the steps named in the step's in list.
//   - Out with the AsInput values of the steps named in its out list. The
//     step writes its results into them.
//   - Optional with the AsInput values of the steps named in its optional
//     list, keyed by step name, when the proc implements OptionalTaker.
//   - Run, with a Reporter for the step's warnings and progress.
//   - AsInput, once. The result is passed to every step that names this one
//     in its in, out or optional list. Steps writing into it through Out mutate it, so
//     a value others write into must be a pointer or another reference.
//
// Because the types are known before anything runs, graph formation checks
// every edge in the spec against them. Naming a step that has no AsInput,
// listing a wrong number of ins or outs, or naming a step whose AsInputType
// does not fit an argument fails formation, and no step is executed.
type Proc interface {
	// ParamType returns the type a step's param is decoded into with
	// encoding/json/v2. Param keys match the JSON names of its fields
	// case-sensitively. Give every field meant to be set from a spec a json
	// tag. An unknown key is no error. Capture it with a field
	// Unknown map[string]any `json:",embed"` and implement UnknownKeyer, and
	// Graph.Warnings reports it. Nil means the proc takes no param.
	ParamType() reflect.Type
	// InTypes returns the argument types of the instance's In method.
	InTypes() []reflect.Type
	// OutTypes returns the argument types of the instance's Out method.
	OutTypes() []reflect.Type
	// AsInputType returns the result type of the instance's AsInput method.
	// Nil means other steps cannot name this one in their in, out or
	// optional lists.
	AsInputType() reflect.Type
	// Instantiate returns a new instance.
	//
	// Graph formation calls it with dryRun set, to sanity-check the graph:
	// the instance's methods are checked against the declared types and its
	// Param is called, then the instance is dropped without Run. A dry-run
	// instance must validate its param in Param, but neither Instantiate nor
	// Param may open files, start processes or otherwise touch state outside
	// the process. Checks that need such state belong in an instance created
	// with dryRun unset, which is the one that runs.
	//
	// The instance's methods must match the types the proc declares. See
	// Instance for the methods of readInstance:
	//
	//	type ReadProc struct{}
	//
	//	func (ReadProc) ParamType() reflect.Type {
	//		return reflect.TypeFor[ReadParam]()
	//	}
	//
	//	func (ReadProc) InTypes() []reflect.Type {
	//		return []reflect.Type{reflect.TypeFor[*Source]()}
	//	}
	//
	//	func (ReadProc) OutTypes() []reflect.Type {
	//		return []reflect.Type{reflect.TypeFor[*Sink]()}
	//	}
	//
	//	func (ReadProc) AsInputType() reflect.Type {
	//		return reflect.TypeFor[*[]byte]()
	//	}
	//
	//	func (ReadProc) Instantiate(context.Context, bool) (workflow.Instance, error) {
	//		return &readInstance{}, nil
	//	}
	Instantiate(ctx context.Context, dryRun bool) (Instance, error)
	// CleanUp releases what the proc holds for its instance once every step
	// of a run is done, such as values handed out through AsInput that hold
	// open resources. An instance's own state is dropped with the instance
	// after its Run. A result a caller reads after the run stays.
	CleanUp(ctx context.Context) error
}

// OptionalTaker is implemented by a Proc whose steps take optional inputs:
// the AsInput values of the steps a step names in its optional list. A step
// names any number of them, and the proc tells them apart by step name.
//
// An instance of such a proc has one more method, called after Out:
//
//	Optional(in map[string]T)
//
// T is OptionalType. The map holds the AsInput value of each named step
// under its name, and it is empty when the step names none. A nil
// OptionalType means the proc takes no optional inputs, so that a proc type
// shared by several kinds can opt in per kind.
//
// Graph formation fails when a step names optional inputs for a proc that
// takes none, names a step without AsInput, names a step whose AsInputType
// is not assignable to T, names itself, names one step twice, or names a
// step its in or out list names too.
type OptionalTaker interface {
	// OptionalType returns the type every optional input must be assignable
	// to, such as any.
	OptionalType() reflect.Type
}

// SettingTaker is implemented by a Proc whose steps take settings: keys
// that Spec.Defaults gives to every step taking them and that the param of
// a step overrides, as allow_type_errors is.
//
// An instance of such a proc has one more method, called after Param:
//
//	Settings(s map[string]any) error
//
// s holds the value of each key of SettingKeys that the param of the step
// gives, else the value Spec.Defaults gives. It lacks a key neither gives.
// The keys are taken out of the param before it is decoded into ParamType,
// so the param type does not declare them. An error fails the step as an
// error of Param does.
type SettingTaker interface {
	// SettingKeys returns the keys the steps of the proc take.
	SettingKeys() []string
}

// BoolSetting returns the bool settings s gives under key, and false when
// s lacks key. A value other than a bool is an error.
func BoolSetting(s map[string]any, key string) (bool, error) {
	v, ok := s[key]
	if !ok {
		return false, nil
	}

	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s: %v is not a bool", key, v)
	}

	return b, nil
}

// settingKeys returns the SettingKeys of p, nil when p takes no settings.
func settingKeys(p Proc) []string {
	if s, ok := p.(SettingTaker); ok {
		return s.SettingKeys()
	}

	return nil
}

// splitSettings returns the settings of a step taking keys, from its raw
// param and from defaults, and the raw param without them. A param other
// than a table keeps its keys.
func splitSettings(raw any, keys []string, defaults map[string]any) (map[string]any, any) {
	if len(keys) == 0 {
		return nil, raw
	}

	table, isTable := raw.(map[string]any)
	if isTable {
		table = maps.Clone(table)
	}

	settings := map[string]any{}

	for _, k := range keys {
		if v, ok := table[k]; ok {
			settings[k] = v
			delete(table, k)
		} else if v, ok := defaults[k]; ok {
			settings[k] = v
		}
	}

	if isTable {
		return settings, table
	}

	return settings, raw
}

// optionalType returns the OptionalType of p, nil when p takes no optional
// inputs.
func optionalType(p Proc) reflect.Type {
	if o, ok := p.(OptionalTaker); ok {
		return o.OptionalType()
	}

	return nil
}

// Instance is a configured proc ready to run once. See Proc for the Param,
// In, Out and AsInput methods it also has.
//
// The argument and result types of the concrete methods must match the
// types the proc declares. For ReadProc, shown under Proc.Instantiate:
//
//	func (i *readInstance) Param(p ReadParam) error          // ParamType
//	func (i *readInstance) In(src *Source)                   // InTypes
//	func (i *readInstance) Out(dst *Sink)                    // OutTypes
//	func (i *readInstance) Run(ctx context.Context, r workflow.Reporter) error
//	func (i *readInstance) AsInput() *[]byte                 // AsInputType
//
// With a nil ParamType, Param is Param() error. With empty InTypes or
// OutTypes, In or Out takes no argument.
//
// Run reports through r what the caller should hear about without the step
// failing, such as a skipped input, and how far it has got. r is valid only
// until Run returns. See Reporter for what happens to later calls.
type Instance interface {
	Run(ctx context.Context, r Reporter) error
}
