package genopt

import (
	"fmt"
	"io/fs"

	"golang.org/x/tools/go/packages"

	"github.com/ngicks/kama/kamalib/pkg/fileloader"
)

// DocumentLoader finds the documents of a package for a generator that
// reads its package file as a document of its own rather than as an option
// tree. It locates them as Loader locates the package option file, and it
// decodes nothing.
type DocumentLoader struct {
	// ToolName is the tool part of the option-file directive, as kama in
	// //kama:option-file.
	ToolName string
	// Generator selects the args of //ToolName:option-file.
	Generator string
	// PackageFile finds the document of a package whose directives name
	// none, relative to the package directory. No file is found when
	// PackageFile is nil.
	PackageFile fileloader.Input
	// Fragments lets a path a directive names end in # and a fragment,
	// which names a part of the file, such as a JSON pointer. The file is
	// the path before the first #, and Document.Fragment holds the rest.
	// Without Fragments a # belongs to the name of the file.
	Fragments bool
	// Globs lets a path a directive names be a pattern of package
	// github.com/ngicks/kama/kamalib/pkg/pathglob, relative to the package
	// directory, when it holds a character pathglob.HasMeta looks for. The
	// pattern names the files it matches in name order, and takes no
	// fragment. Without Globs such a path names the file of that name.
	Globs bool
}

// NewDocumentLoader returns the DocumentLoader of the generator of tool. A
// package without //tool:option-file generator=<path> has the file
// tool_generator in its directory with the extension of the first of
// formats present. formats defaults to fileloader.DefaultFormats.
func NewDocumentLoader(tool, generator string, formats ...fileloader.Format) DocumentLoader {
	if len(formats) == 0 {
		formats = fileloader.DefaultFormats()
	}

	return DocumentLoader{
		ToolName:  tool,
		Generator: generator,
		PackageFile: fileloader.PathInput{
			Base:    tool + "_" + generator,
			Formats: formats,
		},
	}
}

// Document is a file a DocumentLoader finds.
type Document struct {
	// Name is the path of the file, slash-separated and relative to the
	// root.
	Name string
	// Fragment is the fragment the directive naming the file gives, without
	// the #, when DocumentLoader.Fragments is set. It is empty for a file
	// named without one and for a file PackageFile finds.
	Fragment string
	// Pattern is the pattern matching the file, relative to the root, when
	// DocumentLoader.Globs is set and the directive names a pattern. It is
	// empty otherwise.
	Pattern string
	// Content is the content of the whole file as it is.
	Content []byte
}

// Documents returns the documents of pkg and the warnings of locating them.
// They are the files the option-file directives of pkg name for the
// generator, in file name and position order and each file and fragment
// once, or else the files PackageFile finds in the directory of pkg, in
// name order. A package naming no file and holding no default file has
// none. A pattern, as Globs allows, names the files it matches in name
// order, and one matching no file gives a warning wrapping ErrNoMatch.
//
// fsys is rooted at root, an absolute directory of the OS. pkg must be
// loaded with packages.NeedName, packages.NeedCompiledGoFiles and
// packages.NeedSyntax, and lie under root when its directives name a file.
// An external test package has the files its own directives name only, as
// for Loader. A package without Go files, as go list gives for a directory
// holding test files only when tests are not loaded, has none: a document
// generating into it would make a package of a directory that holds none.
func (l DocumentLoader) Documents(
	fsys fs.FS,
	root string,
	pkg *packages.Package,
) ([]Document, []error, error) {
	if len(pkg.CompiledGoFiles) == 0 && len(pkg.Syntax) == 0 {
		return nil, nil, nil
	}

	ws, err := walk([]*packages.Package{pkg}, l.ToolName)
	if err != nil {
		return nil, nil, err
	}

	files, warnings, err := l.locateWarn(fsys, root, ws[0])
	if err != nil {
		return nil, nil, err
	}

	docs := make([]Document, 0, len(files))

	for _, f := range files {
		b, err := fs.ReadFile(fsys, f.name)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %s: %w", ErrPackageFile, f.at, err)
		}

		docs = append(docs, Document{
			Name: f.name, Fragment: f.fragment, Pattern: f.pattern, Content: b,
		})
	}

	return docs, warnings, nil
}
