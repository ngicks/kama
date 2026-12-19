package kama

import (
	"context"
	"errors"
	"slices"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/opiter"
)

// VerLsOption configures VerLs.
type VerLsOption struct {
	// Dir is the base directory. Empty means the working directory. It must
	// be inside a git work tree.
	Dir string
	// Modules are the directories of the modules to list, relative to Dir.
	// Empty means every module found below Dir.
	Modules []string
	// MaxDepth is how many directories below Dir go.mod is looked for. Zero
	// means DefaultMaxDepth.
	MaxDepth int
	// Id is the textmod id tagging the version.
	Id string
	// Exclude lists path.Match patterns over the module directories, as
	// VerConfig.Exclude does.
	Exclude []string
	// Git runs git. It is ExecGit() when nil.
	Git Git
}

// VerLsResult lists the modules VerLs found.
type VerLsResult struct {
	// Modules are the modules, dependencies first, ties by directory.
	Modules []VerModule
	// Warnings are the warnings of the run, such as an id tagged twice or
	// modules requiring each other.
	Warnings []error
}

// VerModule is a Go module of the repository and its versions.
type VerModule struct {
	// Dir is the directory of the module relative to the base directory,
	// slash-separated. It is "." for the module at the base directory.
	Dir string
	// Module is the directory of the module relative to the top level of
	// the repository, slash-separated. It is empty for the root module.
	Module string
	// Path is the module path its go.mod declares.
	Path string
	// Deps are the Dirs of the in-repo modules its go.mod requires, sorted.
	Deps []string
	// Src is the version in the source mark, the string spec tagged
	// //kama:textmod <id>, format="ver", when HasSrc. SrcFile is the file
	// holding it, relative to the top level of the repository.
	Src     exver.Version
	HasSrc  bool
	SrcFile string
	// Vcs is the highest version among the tags of the module, when HasVcs.
	Vcs    exver.Version
	HasVcs bool
	// Updated tells that the files of the module at HEAD differ from those
	// at the tag of Vcs, or that the module has no tag. The file of the mark
	// and the files of the modules nested in the module do not count.
	Updated bool
	// Warnings are the warnings of reading the source mark.
	Warnings []error
}

// Ver returns the greater of Src and Vcs, or the one that exists.
func (m VerModule) Ver() (exver.Version, bool) {
	switch {
	case m.HasSrc && m.HasVcs:
		if m.Vcs.Compare(m.Src) > 0 {
			return m.Vcs, true
		}

		return m.Src, true
	case m.HasSrc:
		return m.Src, true
	case m.HasVcs:
		return m.Vcs, true
	default:
		return exver.Version{}, false
	}
}

// VerLs lists the Go modules below opt.Dir, or those of opt.Modules, with
// their versions, dependencies first.
//
// It reads the version mark of each module with textmod in inspect mode,
// the tags of the module from git and whether the module changed since its
// highest tag. It changes nothing.
func VerLs(ctx context.Context, opt VerLsOption) (VerLsResult, error) {
	git := opt.Git
	if git == nil {
		git = ExecGit()
	}

	if opt.Id == "" {
		return VerLsResult{}, errors.New("the id is empty; set --id or ver.id")
	}

	w, err := openWorkspace(ctx, opt.Dir, git)
	if err != nil {
		return VerLsResult{}, err
	}
	defer w.Close()

	explicit, err := opiter.TryCollect(
		opiter.SlicesValues(opt.Modules).
			Disassemble(w.key),
	)
	if err != nil {
		return VerLsResult{}, err
	}

	scan, err := scanModules(w, explicit, opt.MaxDepth, opt.Exclude)
	if err != nil {
		return VerLsResult{}, err
	}

	res := VerLsResult{Warnings: scan.warnings}

	for _, m := range scan.mods {
		if len(explicit) > 0 && !slices.Contains(explicit, m.dir) {
			continue
		}

		st, err := describeModule(ctx, w, scan.dirs, m, opt.Id)
		if err != nil {
			return res, err
		}

		res.Warnings = append(res.Warnings, st.Warnings...)
		res.Modules = append(res.Modules, st.VerModule)
	}

	return res, nil
}
