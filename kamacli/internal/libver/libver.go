// Package libver pins the module-wide, release-controlled version string.
//
// The file lives at the fixed path internal/libver/libver.go so a reader
// always knows where the version is; the package declares Version and
// nothing else.
package libver

// Version is the human-readable version string for the whole module.
// kama ver bump finds it by its textmod directive, rewrites it, commits
// and tags the release, then bumps it to the next development version. From
// the repository root:
//
//	just ver bump --release
//
// bumps it together with the version of kamalib, kamalib first. Edit by hand only when the
// release tool is unavailable (e.g. cherry-pick of a release commit). The
// module carries no release helper of its own, such as internal/cmd/release:
// kama ver bump is the release tool.
//
//kama:textmod libver, format="ver"
const Version = "v0.0.3-devel"
