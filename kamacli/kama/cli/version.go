package cli

import (
	"fmt"
	"io"

	"github.com/ngicks/kama/kamacli/internal/versioninfo"
)

// Version writes info and libVersion, the version of kamalib, to w, one
// field each line and one build flag each line. It leaves out the fields the
// build info lacks.
func Version(w io.Writer, info versioninfo.Info, libVersion string) {
	fmt.Fprintf(w, "version:     %s\n", info.Version)
	fmt.Fprintf(w, "kamalib:     %s\n", libVersion)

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

	if len(info.BuildFlags) > 0 {
		fmt.Fprintln(w, "build flags:")
	}

	for _, s := range info.BuildFlags {
		fmt.Fprintf(w, "  %s=%s\n", s.Key, s.Value)
	}
}
