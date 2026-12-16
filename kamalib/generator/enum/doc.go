// Package enum generates enumerations from the directive //kama:enum.
//
// The directive stands in the doc comment of a type declared at the top
// level of a package. It has two variants. A const enum declares a
// constant of the type for each variant. A tagged enum declares a wrapper
// struct holding one of a set of types that implement an interface, with
// JSON and XML encodings that tell the types apart by a tag.
//
// The generator edits the files of the packages in place. It writes every
// declaration directly below the type declaration holding the directive,
// in the same file.
//
// # Directive
//
// The args of the directive are Starlark call args, as the expr package
// of dircmnt reads them: comma-separated items, each positional or
// name=value. A directive may span several //kama:enum lines of one doc
// comment. Each line is parsed on its own and the items of the lines are
// joined in source order.
//
// An item is an option or a variant. These items are options:
//
//   - export, or export=True or export=False, exports the constants of a
//     const enum.
//   - tagged, or tagged=True or tagged=False, selects the tagged variant.
//   - name=Pet or name="Pet" names the wrapper of a tagged enum.
//   - tag="kind" names the tag of a tagged enum.
//
// Every other item is a variant. A variant is a bare word Name, which
// omits the value, or Name=value. The form variant("Name") or
// variant("Name", value) names a variant the bare form cannot carry: a
// word that cannot be a Starlark name, such as None, True, False or a
// Starlark keyword, a word that names an option, or a type of another
// package.
//
// # Const enum
//
// A const enum stands on a defined type that is no interface:
//
//	//kama:enum Red="red", Green="green", Blue
//	type Color string
//
// The generator writes a const declaration and a func reporting whether a
// value is one of the constants:
//
//	//kama:generated kama:enum
//	const (
//		ColorRed   Color = "red"
//		ColorGreen Color = "green"
//		ColorBlue  Color = "Blue"
//	)
//
//	// IsColor reports whether v is one of the constants of Color.
//	//
//	//kama:generated kama:enum
//	func IsColor(v Color) bool {
//		return v == ColorRed ||
//			v == ColorGreen ||
//			v == ColorBlue
//	}
//
// The name of a constant is the name of the type followed by the name of
// the variant as written, so an unexported type gets unexported constants.
// The option export makes the first letter of the type name upper case in
// the names of the constants. A type name whose first letter has no upper
// case, such as _color, keeps its names, and the generator warns, wrapping
// ErrExport.
//
// The func is named Is followed by the prefix of the constants when that
// prefix is exported, as in IsColor. The option export on the type level
// gives IsLevel. Otherwise the func is named is followed by the type name
// with its first letter upper case: isShade for the type shade, and
// is_hidden for the type _hidden. The func compares the value with each
// constant in turn. Two variants may therefore share a value.
//
// The value is written as Go spells it: a number as written, a string
// quoted, True and False as true and false, and a bare word as the Go
// identifier it is, such as another constant of the package. The
// generator does not check that the value converts to the type. The
// compiler reports a value that does not. A variant may omit its value
// only when the underlying type of the type is a string type. The value
// is then the name of the variant.
//
// # Tagged enum
//
// A tagged enum stands on an interface type with exactly one method,
// exported or unexported, that has any parameters and no results. The
// interface embeds nothing. Each variant names a type implementing the
// interface and gives its tag value:
//
//	//kama:enum tagged, name=Pet, tag="kind", Cat="cat", Dog="dog"
//	type petKind interface {
//		isPet()
//	}
//
// A bare word names a type of the package, and its tag value is the name
// of the type. The form variant("<import path>.<Name>", "<tag value>")
// names a type of another package. The type of a variant belongs to the
// module of the package of the directive, and a type of another package
// needs the method of the interface to be exported. The generator picks
// the type T or the pointer *T, whichever implements the interface, T
// first. The options name and tag are required. A tag value is not empty,
// and two variants may not share a tag value.
//
// The generator writes, for a wrapper named Pet:
//
//   - type Pet struct{ value petKind }, with NewPet(v petKind) Pet and
//     the method Value() petKind. The constructor is newPet for an
//     unexported wrapper pet.
//   - type Pet_Unknown, which holds a value whose tag is missing or names
//     no variant: the tag as read in Tag, whether it was present in
//     HasTag, and the raw JSON value in Json. It implements the interface
//     with a method that does nothing.
//   - Validate(stopOnFirstError bool) error, which reports a Pet holding
//     nothing with validator.ErrNil and Pet_Unknown with an error wrapping
//     validator.ErrOneOf, and calls the Validate method of a variant that
//     has one.
//   - MarshalJSONTo and UnmarshalJSONFrom of encoding/json/v2. The JSON
//     form of a Pet is the JSON object of its variant with the tag as its
//     first member: {"kind":"cat",...}. A member of the variant named like
//     the tag is dropped. A value whose tag is missing, is no string or
//     names no variant decodes into Pet_Unknown, which Validate reports.
//     The error of decoding a known variant fails the decoding.
//   - MarshalXML and UnmarshalXML of encoding/xml. The XML form of a Pet
//     is the element of its variant with the tag as an attribute:
//     <Pet kind="cat">...</Pet>. An element whose tag is missing or names
//     no variant is skipped and decodes into Pet_Unknown.
//
// The functions these methods share are declared in the file
// zz_gen.helper.kama_enum.go of the package. The generator adds the
// imports the declarations need to the file, under names that collide
// with no name of the file or the package. A receiver, a parameter or a
// local of a generated function takes no identifier of an import of the
// file and no name of the package.
//
// # Placement
//
// Every declaration the generator writes carries the mark
// //kama:generated kama:enum in its doc comment. A run first strips every
// declaration carrying the mark from each file it edits, then writes the
// declarations of the directives of the file below their type
// declarations. A type of a grouped type declaration gets its
// declarations below the group. A file whose directives were removed
// therefore loses its generated declarations. The generator yields every
// file holding a directive or a marked declaration on every run, so that
// the stale check of package base sees them.
//
// The generator does not compare the declarations it strips with those it
// writes. A hand edit of a marked declaration is lost on the next run.
//
// # Errors and warnings
//
// The generator reports an error, wrapping one of these, for a directive
// it cannot generate from, and stages nothing:
//
//   - ErrDirective: the args do not parse, an item is repeated, is no
//     option or variant, or takes a value it cannot, the directive names
//     no variant or gives options that do not go together, or it stands
//     on no type declared at the top level, on a group of types, on an
//     alias or on a generic type.
//   - ErrConst: a const enum stands on an interface, a constant name is no
//     Go identifier, a constant or the func reporting the constants is
//     declared by hand, or a value is omitted for a type that is no string
//     type or is no number, string, True, False or Go identifier.
//   - ErrTagged: a tagged enum stands on no interface, the interface does
//     not have exactly one method without results, a name the generator
//     declares is declared by hand, a variant names no type that
//     implements the interface or names a type of another module, of a
//     package not loaded or of a package importing the package of the
//     directive, two variants name one type, or a tag value is no string,
//     is empty or is the tag value of another variant.
//
// The generator warns, wrapping ErrExport, about the option export on a
// type name whose first letter has no upper case.
//
// # Proc
//
// The proc, the workflow step kind enum.generate, takes the packages a
// packages.load step loaded as its in and edits their files in its out.
// It reads the types of the packages: a package
// that does not type-check is an error unless the step sets
// allow_type_errors. Hand-written code referring to constants not
// generated yet does not type-check, so a spec sets allow_type_errors on
// the load and on the generate step:
//
//	version: 1
//	steps:
//	  root:
//	    proc: overlayfs.open
//	  load:
//	    proc: packages.load
//	    in: root
//	    param:
//	      patterns: [./...]
//	      allow_type_errors: true
//	  generate:
//	    proc: enum.generate
//	    in: load
//	    out: root
//	    param:
//	      allow_type_errors: true
//	  final:
//	    proc: overlayfs.copy_down
//	    in: root
//	    after: generate
//
// The final copy_down checks that the packages compile with the generated
// declarations. A value that does not convert to its type fails that check.
// The files then stay as they were, and the directive is the place to fix.
//
// The param takes one key. skip_format: true stages the files the proc
// edits without the formatter of its out. The generator inserts the
// declarations as genhelper renders them, with unindented bodies and
// unaligned constants. The code written by hand keeps every byte, and the
// formatter of the project formats the file later. The out records each
// such file, and copy_down reports the number of such files. The shared file
// zz_gen.helper.kama_enum.go is formatted in either case. Without the key,
// the formatter of the out formats every file the proc stages.
package enum
