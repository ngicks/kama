package cli

import (
	"fmt"
	"io"

	"github.com/ngicks/kama/kamacli/internal/versioninfo"
)

// Version writes info to w, one field each line. It leaves out the fields
// the build info lacks.
func Version(w io.Writer, info versioninfo.Info) {
	fmt.Fprintf(w, "version:     %s\n", info.Version)

	if info.Commit != "" {
		modified := ""
		if info.Modified {
			modified = " (modified)"
		}

		fmt.Fprintf(w, "commit:      %s%s\n", info.Commit, modified)
	}

	if info.CommitTime != "" {
		fmt.Fprintf(w, "commit time: %s\n", info.CommitTime)
	}

	if info.GoVersion != "" {
		fmt.Fprintf(w, "go version:  %s\n", info.GoVersion)
	}
}
