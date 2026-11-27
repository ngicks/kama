package cli

import (
	"fmt"
	"io"
	"strings"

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
