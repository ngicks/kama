package kama

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ngicks/go-common/exver"
	"github.com/ngicks/opiter"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// DefaultMaxDepth is how deep VerLs and VerBump look for go.mod below the
// base directory when the option leaves it zero.
const DefaultMaxDepth = 10

// workspace is the base directory of a run and the repository holding it.
//
// The walk, go.mod and the input document are read through root, so a
// module directory or an input file naming a place outside it fails. git
// and the go command run as subprocesses and are not confined by it.
//
// root guards which directories a run accepts. It does not confine the
// version mark: textmod reads and rewrites it through a workflow that takes
// the module directory as a path, and that workflow loads packages with the
// go command, which no root confines. Every directory handed to it is one
// whose go.mod was read through root, so it stays inside the base directory
// unless a symbolic link inside the module leads out.
type workspace struct {
	// base is the absolute base directory.
	base string
	root *os.Root
	git  Git
	// top is the top level of the repository, where git runs.
	top string
	// prefix is base relative to top, slash-separated, without a trailing
	// slash. It is empty when base is top.
	prefix string
}

func openWorkspace(ctx context.Context, dir string, git Git) (workspace, error) {
	base, err := filepath.Abs(cmp.Or(dir, "."))
	if err != nil {
		return workspace{}, err
	}

	top, err := git(ctx, base, "rev-parse", "--show-toplevel")
	if err != nil {
		return workspace{}, fmt.Errorf("find the repository of %s: %w", base, err)
	}

	prefix, err := git(ctx, base, "rev-parse", "--show-prefix")
	if err != nil {
		return workspace{}, err
	}

	root, err := os.OpenRoot(base)
	if err != nil {
		return workspace{}, err
	}

	return workspace{
		base:   base,
		root:   root,
		git:    git,
		top:    strings.TrimSpace(top),
		prefix: strings.TrimSuffix(strings.TrimSpace(prefix), "/"),
	}, nil
}

func (w workspace) Close() error { return w.root.Close() }

// repoDir returns the directory relative to the top level of the
// repository of the directory key relative to base. The top level itself is
// the empty string.
func (w workspace) repoDir(key string) string {
	p := path.Join(w.prefix, key)
	if p == "." {
		return ""
	}

	return p
}

// absDir returns the absolute path of the directory key relative to base.
func (w workspace) absDir(key string) string {
	return filepath.Join(w.base, filepath.FromSlash(key))
}

// key cleans a directory given by the user, relative to base or absolute,
// into a slash-separated path relative to base. It must stay inside base.
func (w workspace) key(dir string) (string, error) {
	p := dir
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(w.base, p)
		if err != nil {
			return "", err
		}

		p = rel
	}

	p = path.Clean(filepath.ToSlash(p))

	// git would read a path starting with a hyphen as an option.
	if strings.HasPrefix(p, "-") {
		return "", fmt.Errorf("module directory %q starts with a hyphen", dir)
	}

	if !filepath.IsLocal(filepath.FromSlash(p)) && p != "." {
		return "", fmt.Errorf("module directory %q leaves %s", dir, w.base)
	}

	return p, nil
}

// goModule is a go.mod found below the base directory.
type goModule struct {
	// dir is the directory relative to base, slash-separated, "." for base.
	dir  string
	file *modfile.File
	// deps are the dirs of the other modules its go.mod requires, sorted.
	deps []string
}

func (m goModule) path() string { return m.file.Module.Mod.Path }

// moduleScan is what scanModules found.
type moduleScan struct {
	// mods are the modules to list, dependencies first, ties by directory.
	// The excluded modules are not among them.
	mods []goModule
	// dirs are the directories of every module found, excluded ones too.
	// The files of a module nested in another never count as the files of
	// the other, so the excluded modules still shape the pathspecs.
	dirs     []string
	warnings []error
}

// scanModules finds the modules below the base directory of w, up to
// maxDepth directories down, and adds the ones explicit names. It skips
// vendor, testdata and directories whose name starts with a dot or an
// underscore, as the go command does for packages. An explicit directory is
// taken also when the walk skips it.
//
// It leaves out a module whose path is unfetchable and a module whose
// directory matches a pattern of exclude. An excluded module is no
// dependency of another. Naming one in explicit gives a warning.
func scanModules(
	w workspace,
	explicit []string,
	maxDepth int,
	exclude []string,
) (moduleScan, error) {
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}

	for _, pat := range exclude {
		if _, err := path.Match(pat, ""); err != nil {
			return moduleScan{}, fmt.Errorf("ver.exclude: pattern %q: %w", pat, err)
		}
	}

	dirs, err := walkModules(w.root.FS(), maxDepth)
	if err != nil {
		return moduleScan{}, err
	}

	for _, d := range explicit {
		if slices.Contains(dirs, d) {
			continue
		}

		if _, err := w.root.Stat(filepath.Join(filepath.FromSlash(d), "go.mod")); err != nil {
			return moduleScan{}, fmt.Errorf("module directory %s: %w", d, err)
		}

		dirs = append(dirs, d)
	}

	res := moduleScan{dirs: dirs}
	mods := make([]goModule, 0, len(dirs))

	for _, d := range dirs {
		name := path.Join(d, "go.mod")

		b, err := w.root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return moduleScan{}, err
		}

		f, err := modfile.ParseLax(name, b, nil)
		if err != nil {
			return moduleScan{}, err
		}

		if f.Module == nil {
			return moduleScan{}, fmt.Errorf("%s has no module directive", name)
		}

		m := goModule{dir: d, file: f}

		if reason := excludeReason(m, exclude); reason != "" {
			if slices.Contains(explicit, d) {
				res.warnings = append(res.warnings, fmt.Errorf("%s %s; skipped", d, reason))
			}

			continue
		}

		mods = append(mods, m)
	}

	byPath := map[string]string{}
	for _, m := range mods {
		byPath[m.path()] = m.dir
	}

	for i, m := range mods {
		mods[i].deps = opiter.SlicesValues(m.file.Require).
			Map(func(r *modfile.Require) string { return byPath[r.Mod.Path] }).
			Filter(func(d string) bool { return d != "" && d != m.dir }).
			Collect(slices.Sorted)
		mods[i].deps = slices.Compact(mods[i].deps)
	}

	sorted, warnings := orderModules(mods)
	res.mods = sorted
	res.warnings = append(res.warnings, warnings...)

	return res, nil
}

// excludeReason tells why m is left out of the listing, or returns "" when
// it is not.
func excludeReason(m goModule, exclude []string) string {
	if unfetchable(m.path()) {
		return fmt.Sprintf(
			"has the module path %s, which cannot be fetched over the network",
			m.path(),
		)
	}

	pat, ok := opiter.SlicesValues(exclude).
		Filter(func(pat string) bool { ok, _ := path.Match(pat, m.dir); return ok }).
		First().
		Unpack()
	if ok {
		return fmt.Sprintf("is excluded by the ver.exclude pattern %q", pat)
	}

	return ""
}

// unfetchable tells whether the module path modPath cannot be fetched over
// the network. Nothing can require such a module by version, so it has
// nothing to release and no one pins it. It is a test fixture or a local
// tool, such as a module example.invalid/suite.
//
// module.CheckPath rejects a path whose first element has no dot, which
// covers a bare localhost. The reserved top-level names come from RFC 2606
// and RFC 6761. The reserved second-level names of RFC 2606 count too: Go's
// own tests and docs name modules that do not exist under example.com.
func unfetchable(modPath string) bool {
	if module.CheckPath(modPath) != nil {
		return true
	}

	host, _, _ := strings.Cut(modPath, "/")

	switch host[strings.LastIndex(host, ".")+1:] {
	case "invalid", "test", "example", "localhost":
		return true
	}

	return opiter.SlicesValues([]string{"example.com", "example.org", "example.net"}).
		Any(func(d string) bool { return host == d || strings.HasSuffix(host, "."+d) })
}

func walkModules(fsys fs.FS, maxDepth int) ([]string, error) {
	var dirs []string

	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if p == "." {
				return nil
			}

			name := d.Name()
			if name == "vendor" || name == "testdata" ||
				strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				strings.Count(p, "/")+1 > maxDepth {
				return fs.SkipDir
			}

			return nil
		}

		if d.Name() == "go.mod" && d.Type().IsRegular() {
			dirs = append(dirs, path.Dir(p))
		}

		return nil
	})

	return dirs, err
}

// orderModules returns mods dependencies first, ties by directory. Modules
// on a cycle come last, by directory, with a warning.
func orderModules(mods []goModule) ([]goModule, []error) {
	rest := make(map[string]goModule, len(mods))
	for _, m := range mods {
		rest[m.dir] = m
	}

	pending := func(d string) bool { _, ok := rest[d]; return ok }

	var out []goModule

	for len(rest) > 0 {
		ready := opiter.MapsSorted(rest).
			OmitF().
			Filter(func(m goModule) bool { return !slices.ContainsFunc(m.deps, pending) }).
			CollectSlice()
		if len(ready) == 0 {
			cycle := opiter.MapsSorted(rest).
				OmitL().
				CollectSlice()

			out = opiter.MapsSorted(rest).
				OmitF().
				AppendSeq(out)

			return out, []error{fmt.Errorf(
				"the modules %s require each other; they are ordered by directory",
				strings.Join(cycle, ", "),
			)}
		}

		for _, m := range ready {
			delete(rest, m.dir)
		}

		out = append(out, ready...)
	}

	return out, nil
}

// nestedExcludes returns the pathspecs excluding the modules at dirs inside
// the module at repoDir, which git diff and git log would count as changes
// of it.
func nestedExcludes(w workspace, dirs []string, repoDir string) []string {
	return opiter.SlicesValues(dirs).
		Map(w.repoDir).
		Filter(func(d string) bool {
			return d != repoDir && (repoDir == "" || strings.HasPrefix(d, repoDir+"/"))
		}).
		Map(func(d string) string { return ":(exclude)" + d }).
		CollectSlice()
}

// pathspecs returns the pathspecs of the files of the module at repoDir.
func pathspecs(w workspace, dirs []string, repoDir string) []string {
	return append([]string{cmpOrDot(repoDir)}, nestedExcludes(w, dirs, repoDir)...)
}

// moduleState is what the source and git tell of a module.
type moduleState struct {
	VerModule
	// tv is the version mark, when VerModule.HasSrc.
	tv taggedVersion
}

// describeModule reads the version mark of m, its tags and whether it
// changed since its highest tag.
func describeModule(
	ctx context.Context,
	w workspace,
	dirs []string,
	m goModule,
	id string,
) (moduleState, error) {
	repoDir := w.repoDir(m.dir)

	st := moduleState{
		Dir:    m.dir,
		Module: repoDir,
		Path:   m.path(),
		Deps:   m.deps,
	}

	tv, err := readVersion(ctx, w.absDir(m.dir), id)

	switch {
	case errors.Is(err, ErrNoVersion):
	case err != nil:
		return st, fmt.Errorf("%s: %w", m.dir, err)
	default:
		st.tv = tv
		st.Src, st.HasSrc = tv.current, true
		st.SrcFile = path.Join(repoDir, tv.record.File)
		st.Warnings = tv.warnings
	}

	st.Vcs, st.HasVcs, err = highestTag(ctx, w, repoDir)
	if err != nil {
		return st, err
	}

	if !st.HasVcs {
		st.Updated = true
		return st, nil
	}

	specs := pathspecs(w, dirs, repoDir)

	// After a final release, ver bump commits the next development version
	// on top of the tag. That commit alone must not make the module
	// updated, so the file of the mark is left out of the comparison.
	if st.HasSrc {
		specs = append(specs, ":(exclude)"+st.SrcFile)
	}

	out, err := w.git(ctx, w.top, append(
		[]string{"diff", "--name-only", withPrefix(repoDir, st.Vcs), "HEAD", "--"},
		specs...)...)
	if err != nil {
		return st, err
	}

	st.Updated = strings.TrimSpace(out) != ""

	return st, nil
}

// highestTag returns the highest version among the tags of the module at
// repoDir.
func highestTag(ctx context.Context, w workspace, repoDir string) (exver.Version, bool, error) {
	pattern := "v*"
	if repoDir != "" {
		pattern = repoDir + "/v*"
	}

	out, err := w.git(ctx, w.top, "tag", "--list", "--", pattern)
	if err != nil {
		return exver.Version{}, false, err
	}

	v, ok := opiter.StringsLines(out).
		Map(strings.TrimSpace).
		Filter(func(tag string) bool { return isModuleTag(repoDir, tag) }).
		Map(func(tag string) exver.Version {
			v, _ := moduleTagVersion(repoDir, tag)
			return v
		}).
		MaxFunc(exver.Version.Compare).
		Unpack()

	return v, ok, nil
}

// stalePin returns the pin moving the requirement of m on dep, a module with
// a version mark described by st, to the highest tag of dep, when m
// requires a lower version.
func stalePin(m, dep goModule, st moduleState) (Pin, bool) {
	if !st.HasVcs {
		return Pin{}, false
	}

	tag := st.Vcs.String()
	if !semver.IsValid(tag) {
		return Pin{}, false
	}

	req, ok := opiter.SlicesValues(m.file.Require).
		Filter(func(r *modfile.Require) bool { return r.Mod.Path == dep.path() }).
		First().
		Unpack()
	if !ok || semver.Compare(req.Mod.Version, tag) >= 0 {
		return Pin{}, false
	}

	return Pin{Dir: dep.dir, Module: st.Module, Path: dep.path(), Version: tag, Stale: true}, true
}

// unmarkedPin returns the pin moving the requirement of m on dep, a module
// without a version mark, to the last commit touching dep, when m requires
// dep by a pseudo-version whose commit differs from it in the files of dep.
// A requirement that a replace directive of m redirects is left alone.
//
// The error is a warning: the pin is skipped.
func unmarkedPin(
	ctx context.Context,
	w workspace,
	dirs []string,
	m, dep goModule,
) (Pin, bool, error) {
	if slices.ContainsFunc(
		m.file.Replace,
		func(r *modfile.Replace) bool { return r.Old.Path == dep.path() },
	) {
		return Pin{}, false, nil
	}

	req, ok := opiter.SlicesValues(m.file.Require).
		Filter(func(r *modfile.Require) bool { return r.Mod.Path == dep.path() }).
		First().
		Unpack()
	if !ok || !module.IsPseudoVersion(req.Mod.Version) {
		return Pin{}, false, nil
	}

	rev, err := module.PseudoVersionRev(req.Mod.Version)
	if err != nil {
		return Pin{}, false, nil
	}

	depDir := w.repoDir(dep.dir)
	specs := pathspecs(w, dirs, depDir)

	last, err := w.git(ctx, w.top, append([]string{"rev-list", "-1", "HEAD", "--"}, specs...)...)
	if err != nil {
		return Pin{}, false, err
	}

	last = strings.TrimSpace(last)
	if last == "" || strings.HasPrefix(last, rev) {
		return Pin{}, false, nil
	}

	diff, err := w.git(
		ctx,
		w.top,
		append([]string{"diff", "--name-only", rev, last, "--"}, specs...)...)
	if err != nil {
		return Pin{}, false, fmt.Errorf(
			"%s: compare %s at %s with its last commit %s: %w",
			m.dir, dep.dir, rev, last, err,
		)
	}

	if strings.TrimSpace(diff) == "" {
		return Pin{}, false, nil
	}

	return Pin{
		Dir:      dep.dir,
		Module:   depDir,
		Path:     dep.path(),
		Version:  last,
		Unmarked: true,
	}, true, nil
}
