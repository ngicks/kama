package cli

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/ngicks/opiter"

	"github.com/ngicks/kama/kamacli/kama"
)

// BumpLibver writes the report of a run of kama.BumpLibver to w: the old
// and the new version, the tag, the next development version, the commits
// and what was pushed. A dry run reports what it would do.
func BumpLibver(w io.Writer, res kama.BumpLibverResult) {
	would := ""
	if res.DryRun {
		would = "would "
	}

	fmt.Fprintf(w, "current: %s (%s)\n", res.Current, res.File)
	fmt.Fprintf(w, "new:     %s\n", res.New)

	if res.NoCommit {
		fmt.Fprintf(
			w,
			"%srewrite %s; commit, tag and push skipped (--no-commit)\n",
			would,
			res.File,
		)

		return
	}

	if res.Tag != "" {
		fmt.Fprintf(w, "tag:     %s\n", res.Tag)
	}

	if res.HasNext {
		fmt.Fprintf(w, "next:    %s\n", res.Next)
	}

	for _, c := range res.Commits {
		fmt.Fprintf(w, "%scommit: %s\n", would, c)
	}

	if res.SkipPush {
		fmt.Fprintf(w, "push skipped (--skip-push)\n")
	} else {
		fmt.Fprintf(w, "%spush:   %s to %s\n", would, strings.Join(res.Pushed, ", "), res.Remote)
	}

	if res.DryRun {
		fmt.Fprintln(w, "dry run: nothing changed")
	}
}

// BumpLibverStopped writes the report of a run of kama.BumpLibver that
// failed after it changed the repository: the steps done, the steps not
// done, the commands that finish the run by hand and the commands that undo
// it by hand. The commands are suggestions; kama runs none of them.
func BumpLibverStopped(w io.Writer, res kama.BumpLibverResult) {
	steps := res.Steps()
	todo := steps[min(len(res.Done), len(steps)):]

	fmt.Fprintln(w, "bump-libver stopped before it finished; it undid nothing.")
	fmt.Fprintln(w, "done:")

	for _, s := range res.Done {
		fmt.Fprintf(w, "  %s\n", doneText(res, s))
	}

	fmt.Fprintln(w, "not done:")

	for _, s := range todo {
		fmt.Fprintf(w, "  %s\n", todoText(res, s))
	}

	fmt.Fprintln(w, "to finish by hand, run:")

	for _, s := range todo {
		fmt.Fprintf(w, "  %s\n", finishCommand(res, s))
	}

	fmt.Fprintln(w, "or to undo by hand, run:")

	for _, c := range undoCommands(res) {
		fmt.Fprintf(w, "  %s\n", c)
	}
}

func doneText(res kama.BumpLibverResult, s kama.Step) string {
	switch s {
	case kama.StepRewrite:
		return fmt.Sprintf("rewrote %s to %s", res.File, res.New)
	case kama.StepRewriteNext:
		return fmt.Sprintf("rewrote %s to %s", res.File, res.Next)
	case kama.StepStage, kama.StepStageNext:
		return "staged " + res.File
	case kama.StepCommit:
		return "committed " + res.Commits[0]
	case kama.StepCommitNext:
		return "committed " + res.Commits[1]
	case kama.StepTag:
		return "tagged " + res.Tag + " locally"
	case kama.StepPush:
		return fmt.Sprintf("pushed %s to %s", strings.Join(res.Pushed, ", "), res.Remote)
	}

	return string(s)
}

func todoText(res kama.BumpLibverResult, s kama.Step) string {
	switch s {
	case kama.StepRewrite:
		return fmt.Sprintf("rewrite %s to %s", res.File, res.New)
	case kama.StepRewriteNext:
		return fmt.Sprintf("rewrite %s to %s", res.File, res.Next)
	case kama.StepStage, kama.StepStageNext:
		return "stage " + res.File
	case kama.StepCommit:
		return "commit " + res.Commits[0]
	case kama.StepCommitNext:
		return "commit " + res.Commits[1]
	case kama.StepTag:
		return "tag " + res.Tag
	case kama.StepPush:
		return fmt.Sprintf("push %s to %s", strings.Join(res.Pushed, ", "), res.Remote)
	}

	return string(s)
}

func finishCommand(res kama.BumpLibverResult, s kama.Step) string {
	rewrite := func(v fmt.Stringer) string {
		args := []string{"kama", "bump-libver", "--no-commit", "--id", res.Id, "--set", v.String()}
		if res.Module != "" {
			args = append(args, res.Module)
		}

		return shellJoin(args...)
	}

	switch s {
	case kama.StepRewrite:
		return rewrite(res.New)
	case kama.StepRewriteNext:
		return rewrite(res.Next)
	case kama.StepStage, kama.StepStageNext:
		return shellJoin("git", "add", "--", res.File)
	case kama.StepCommit:
		return shellJoin("git", "commit", "-m", res.Commits[0])
	case kama.StepCommitNext:
		return shellJoin("git", "commit", "-m", res.Commits[1])
	case kama.StepTag:
		return shellJoin("git", "tag", "-a", "-m", res.Tag, "--", res.Tag)
	case kama.StepPush:
		args := []string{"git", "push", "--atomic", res.Remote, res.Branch}
		if res.Tag != "" {
			args = append(args, "refs/tags/"+res.Tag)
		}

		return shellJoin(args...)
	}

	return string(s)
}

// undoCommands returns the commands restoring the repository to its state
// before the run. A push is the last step, so a stopped run pushed nothing.
func undoCommands(res kama.BumpLibverResult) []string {
	var out []string

	if slices.Contains(res.Done, kama.StepTag) {
		out = append(out, shellJoin("git", "tag", "-d", res.Tag))
	}

	commits := opiter.WrapSeq(slices.Values(res.Done)).
		Filter(func(s kama.Step) bool { return s == kama.StepCommit || s == kama.StepCommitNext }).
		Count()

	switch {
	case commits > 0:
		out = append(out, fmt.Sprintf("git reset --hard HEAD~%d", commits))
	case len(res.Done) > 0:
		out = append(out, shellJoin("git", "checkout", "HEAD", "--", res.File))
	}

	return out
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_./@:+=,-]+$`)

// shellJoin joins args into a command line a POSIX shell splits back into
// args.
func shellJoin(args ...string) string {
	quoted := opiter.WrapSeq(slices.Values(args)).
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
