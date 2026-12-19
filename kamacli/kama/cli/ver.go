package cli

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamacli/kama"
)

// VerLs writes the modules of res to w, one line each, dependencies first,
// in aligned columns: the directory, the version in the source mark, the
// highest tag, "updated" when the module changed since its highest tag or
// has none, and the in-repo dependencies.
func VerLs(w io.Writer, res kama.VerLsResult) {
	rows := opiter.SlicesValues(res.Modules).
		Map(lsRow).
		CollectSlice()

	widths := make([]int, 4)

	for _, row := range rows {
		for i := range widths {
			widths[i] = max(widths[i], len(row[i]))
		}
	}

	for _, row := range rows {
		var b strings.Builder

		for i, cell := range row {
			if i > 0 {
				b.WriteString("  ")
			}

			b.WriteString(cell)

			if i < len(widths) {
				b.WriteString(strings.Repeat(" ", widths[i]-len(cell)))
			}
		}

		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
}

func lsRow(m kama.VerModule) []string {
	src, vcs := "-", "-"
	if m.HasSrc {
		src = m.Src.String()
	}

	if m.HasVcs {
		vcs = m.Vcs.String()
	}

	updated := ""
	if m.Updated {
		updated = "updated"
	}

	deps := ""
	if len(m.Deps) > 0 {
		deps = "deps " + strings.Join(m.Deps, ",")
	}

	return []string{m.Dir, src, "tagged " + vcs, updated, deps}
}

// VerLsJson writes the version document of res to w, the shape kama ver
// bump --input reads.
func VerLsJson(w io.Writer, res kama.VerLsResult) error {
	b, err := kama.MarshalVerDoc(res.Modules)
	if err != nil {
		return err
	}

	_, err = w.Write(b)

	return err
}

// VerBump writes the report of a run of kama.VerBump to w: for each module
// the old and the new version, the tag, the next development version, the
// pins, the commits and what was pushed, then the modules skipped. A dry
// run reports what it would do.
func VerBump(w io.Writer, res kama.VerBumpResult) {
	would := ""
	if res.DryRun {
		would = "would "
	}

	if len(res.Modules) == 0 {
		fmt.Fprintln(w, "nothing to bump")
	}

	for i, b := range res.Modules {
		if i > 0 {
			fmt.Fprintln(w)
		}

		fmt.Fprintf(w, "module:  %s\n", b.Dir)
		fmt.Fprintf(w, "current: %s (%s)\n", b.Current, b.File)
		fmt.Fprintf(w, "new:     %s\n", b.New)

		if b.NoCommit {
			fmt.Fprintf(
				w,
				"%srewrite %s; commit, tag and push skipped (--no-commit)\n",
				would,
				b.File,
			)

			continue
		}

		if b.Tag != "" {
			fmt.Fprintf(w, "tag:     %s\n", b.Tag)
		}

		if b.HasNext {
			fmt.Fprintf(w, "next:    %s\n", b.Next)
		}

		for _, p := range b.Pins {
			fmt.Fprintf(w, "%spin:    %s\n", would, pinText(p))
		}

		if len(b.Pins) > 0 {
			fmt.Fprintf(w, "%scommit: %s\n", would, b.PinSubject())
		}

		for _, c := range b.Commits {
			fmt.Fprintf(w, "%scommit: %s\n", would, c)
		}

		if b.SkipPush {
			fmt.Fprintf(w, "push skipped (--skip-push)\n")
		} else {
			fmt.Fprintf(w, "%spush:   %s to %s\n", would, strings.Join(b.Pushed, ", "), b.Remote)
		}
	}

	for _, s := range res.Skipped {
		fmt.Fprintf(w, "skipped: %s is %s already\n", s.Dir, s.Version)
	}

	if res.DryRun {
		fmt.Fprintln(w, "dry run: nothing changed")
	}
}

// pinText names the dependency of p and the version it is pinned at, or,
// before the commit is made, the commit it will be pinned at.
func pinText(p kama.Pin) string {
	dep := cmpOrDot(p.Module)
	if p.Version == "" {
		return dep + " at the last commit of its bump"
	}

	return dep + " at " + p.Version
}

// VerBumpStopped writes the report of a run of kama.VerBump that failed
// after it changed the repository: the modules finished, the steps of the
// stopped module done and not done, the modules not started, the commands
// that finish the stopped module by hand, the commands that undo it by hand
// and the commands that continue the run. An empty line separates the
// chunks and ends the report, which the error of the run follows. The
// commands are suggestions; kama runs none of them.
func VerBumpStopped(w io.Writer, res kama.VerBumpResult) {
	stopped, notStarted, ok := res.Stopped()
	if !ok {
		return
	}

	fmt.Fprintln(w, "ver bump stopped before it finished; it undid nothing.")
	fmt.Fprintln(w)

	if res.Finished > 0 {
		state := "pushed"

		switch {
		case res.NoCommit:
			state = "versions rewritten (--no-commit)"
		case res.SkipPush:
			state = "committed locally (--skip-push)"
		}

		fmt.Fprintf(w, "finished, %s:\n", state)

		for _, b := range res.Modules[:res.Finished] {
			fmt.Fprintf(w, "  %s\n", b.Dir)
		}

		fmt.Fprintln(w)
	}

	steps := stopped.Steps()
	todo := steps[min(len(stopped.Done), len(steps)):]

	fmt.Fprintf(w, "stopped: %s\n", stopped.Dir)
	fmt.Fprintln(w, "done:")

	for _, s := range stopped.Done {
		fmt.Fprintf(w, "  %s\n", doneText(stopped, s))
	}

	fmt.Fprintln(w, "not done:")

	for _, s := range todo {
		fmt.Fprintf(w, "  %s\n", todoText(stopped, s))
	}

	fmt.Fprintln(w)

	if len(notStarted) > 0 {
		fmt.Fprintln(w, "not started:")

		for _, b := range notStarted {
			fmt.Fprintf(w, "  %s\n", b.Dir)
		}

		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "to finish by hand, run from the repository root:")

	for _, s := range todo {
		fmt.Fprintf(w, "  %s\n", finishCommand(stopped, s))
	}

	fmt.Fprintln(w)

	if len(notStarted) > 0 {
		fmt.Fprintln(w, "after finishing by hand, continue from the repository root with:")
		fmt.Fprintf(w, "  %s\n", continueCommand(res, notStarted))
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "or to undo by hand, run from the repository root:")

	for _, c := range undoCommands(stopped) {
		fmt.Fprintf(w, "  %s\n", c)
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "after undoing by hand, continue from the repository root with:")
	fmt.Fprintf(
		w,
		"  %s\n",
		continueCommand(res, append([]kama.ModuleBump{stopped}, notStarted...)),
	)
	fmt.Fprintln(w)
}

// continueCommand returns the kama command bumping mods as res bumped them.
// It names the modules: once a dependency is released, a run with nothing
// given no longer selects its unchanged dependents. A module whose version
// came from the input is given its version in a reduced input document,
// and the other modules of that document are bumped by the flags.
func continueCommand(res kama.VerBumpResult, mods []kama.ModuleBump) string {
	args := []string{"kama", "ver", "bump"}

	def := kama.DefaultConfig().Ver
	if res.Config.Id != def.Id {
		args = append(args, "--id", res.Config.Id)
	}

	if res.Config.DevelSuffix != def.DevelSuffix {
		args = append(args, "--devel-suffix", res.Config.DevelSuffix)
	}

	if res.Config.Remote != def.Remote {
		args = append(args, "--remote", res.Config.Remote)
	}

	if res.SkipPush {
		args = append(args, "--skip-push")
	}

	if res.NoCommit {
		args = append(args, "--no-commit")
	}

	byFlags := !slices.ContainsFunc(mods, func(b kama.ModuleBump) bool { return b.Explicit })
	if res.Target != kama.TargetNone && (byFlags ||
		slices.ContainsFunc(mods, func(b kama.ModuleBump) bool { return !b.Explicit })) {
		args = append(args, "--target", string(res.Target))
	}

	if res.Release && (byFlags ||
		slices.ContainsFunc(mods, func(b kama.ModuleBump) bool { return !b.Explicit })) {
		args = append(args, "--release")
	}

	if byFlags {
		return shellJoin(append(args, opiter.SlicesValues(mods).
			Map(func(b kama.ModuleBump) string { return cmpOrDot(b.Module) }).
			CollectSlice()...)...)
	}

	entries := opiter.SlicesValues(mods).
		Map(func(b kama.ModuleBump) string {
			entry := `{"update":true}`
			if b.Explicit {
				entry = `{"ver":` + jsonString(b.New.String()) + `}`
			}

			return jsonString(cmpOrDot(b.Module)) + ":" + entry
		}).
		CollectSlice()

	return shellJoin(append(args, "--input", "{"+strings.Join(entries, ",")+"}")...)
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func doneText(b kama.ModuleBump, s kama.Step) string {
	switch s {
	case kama.StepPinGet:
		return fmt.Sprintf("required %s in %s", strings.Join(b.PinArgs(), ", "), goModOf(b))
	case kama.StepPinTidy:
		return "tidied " + goModOf(b)
	case kama.StepPinStage:
		return "staged " + goModOf(b) + " and go.sum"
	case kama.StepPinCommit:
		return "committed " + b.PinSubject()
	case kama.StepRewrite:
		return fmt.Sprintf("rewrote %s to %s", b.File, b.New)
	case kama.StepRewriteNext:
		return fmt.Sprintf("rewrote %s to %s", b.File, b.Next)
	case kama.StepStage, kama.StepStageNext:
		return "staged " + b.File
	case kama.StepCommit:
		return "committed " + b.Commits[0]
	case kama.StepCommitNext:
		return "committed " + b.Commits[1]
	case kama.StepTag:
		return "tagged " + b.Tag + " locally"
	case kama.StepPush:
		return fmt.Sprintf("pushed %s to %s", strings.Join(b.Pushed, ", "), b.Remote)
	}

	return string(s)
}

func todoText(b kama.ModuleBump, s kama.Step) string {
	switch s {
	case kama.StepPinGet:
		return fmt.Sprintf("require %s in %s", strings.Join(b.PinArgs(), ", "), goModOf(b))
	case kama.StepPinTidy:
		return "tidy " + goModOf(b)
	case kama.StepPinStage:
		return "stage " + goModOf(b) + " and go.sum"
	case kama.StepPinCommit:
		return "commit " + b.PinSubject()
	case kama.StepRewrite:
		return fmt.Sprintf("rewrite %s to %s", b.File, b.New)
	case kama.StepRewriteNext:
		return fmt.Sprintf("rewrite %s to %s", b.File, b.Next)
	case kama.StepStage, kama.StepStageNext:
		return "stage " + b.File
	case kama.StepCommit:
		return "commit " + b.Commits[0]
	case kama.StepCommitNext:
		return "commit " + b.Commits[1]
	case kama.StepTag:
		return "tag " + b.Tag
	case kama.StepPush:
		return fmt.Sprintf("push %s to %s", strings.Join(b.Pushed, ", "), b.Remote)
	}

	return string(s)
}

func finishCommand(b kama.ModuleBump, s kama.Step) string {
	dir := cmpOrDot(b.Module)

	rewrite := func(v fmt.Stringer) string {
		input := fmt.Sprintf(`{%q:{"ver":%q}}`, dir, v.String())
		return shellJoin("kama", "ver", "bump", "--no-commit", "--id", b.Id, "--input", input)
	}

	switch s {
	case kama.StepPinGet:
		return "GOWORK=off " + shellJoin(
			append([]string{"go", "-C", dir, "get"}, b.PinArgs()...)...)
	case kama.StepPinTidy:
		return "GOWORK=off " + shellJoin("go", "-C", dir, "mod", "tidy")
	case kama.StepPinStage:
		return shellJoin("git", "add", "--", goModOf(b), goSumOf(b))
	case kama.StepPinCommit:
		return shellJoin("git", "commit", "-m", b.PinSubject())
	case kama.StepRewrite:
		return rewrite(b.New)
	case kama.StepRewriteNext:
		return rewrite(b.Next)
	case kama.StepStage, kama.StepStageNext:
		return shellJoin("git", "add", "--", b.File)
	case kama.StepCommit:
		return shellJoin("git", "commit", "-m", b.Commits[0])
	case kama.StepCommitNext:
		return shellJoin("git", "commit", "-m", b.Commits[1])
	case kama.StepTag:
		return shellJoin("git", "tag", "-a", "-m", b.Tag, "--", b.Tag)
	case kama.StepPush:
		args := []string{"git", "push", "--atomic", b.Remote, b.Branch}
		if b.Tag != "" {
			args = append(args, "refs/tags/"+b.Tag)
		}

		return shellJoin(args...)
	}

	return string(s)
}

// undoCommands returns the commands restoring the repository to its state
// before the stopped module started. A push is the last step, so the
// stopped module pushed nothing.
func undoCommands(b kama.ModuleBump) []string {
	var out []string

	if slices.Contains(b.Done, kama.StepTag) {
		out = append(out, shellJoin("git", "tag", "-d", b.Tag))
	}

	commits := opiter.SlicesValues(b.Done).
		Filter(func(s kama.Step) bool {
			return s == kama.StepPinCommit || s == kama.StepCommit || s == kama.StepCommitNext
		}).
		Count()

	if commits > 0 {
		return append(out, fmt.Sprintf("git reset --hard HEAD~%d", commits))
	}

	var files []string

	pinned := slices.Contains(b.Done, kama.StepPinGet)
	if pinned {
		files = append(files, goModOf(b))
		if b.GoSum {
			files = append(files, goSumOf(b))
		}
	}

	if slices.Contains(b.Done, kama.StepRewrite) {
		files = append(files, b.File)
	}

	if len(files) > 0 {
		out = append(out, shellJoin(append([]string{"git", "checkout", "HEAD", "--"}, files...)...))
	}

	// go mod tidy may create a go.sum, which HEAD lacks and git checkout
	// cannot restore.
	if pinned && !b.GoSum {
		out = append(out, shellJoin("rm", "-f", "--", goSumOf(b)))
	}

	return out
}

func goModOf(b kama.ModuleBump) string { return joinModule(b.Module, "go.mod") }

func goSumOf(b kama.ModuleBump) string { return joinModule(b.Module, "go.sum") }

func joinModule(module, name string) string {
	if module == "" {
		return name
	}

	return module + "/" + name
}

func cmpOrDot(module string) string {
	if module == "" {
		return "."
	}

	return module
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_./@:+=,-]+$`)

// shellJoin joins args into a command line a POSIX shell splits back into
// args.
func shellJoin(args ...string) string {
	quoted := opiter.SlicesValues(args).
		Map(shellQuote).
		CollectSlice()

	return strings.Join(quoted, " ")
}

func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}

	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
