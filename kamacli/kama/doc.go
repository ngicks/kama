// Package kama is the service behind the kama binary.
//
// The binary has these subcommands:
//
//	kama run [spec]                       run a workflow spec
//	kama bump-libver [flags] [<module>]   cut a release of a Go module
//	kama config [--format tmpl]           print the resolved configuration
//	kama version                          print the versions of kamacli and
//	                                      kamalib, the Go version and the
//	                                      build flags
//
// The global flags are -C/--chdir, --config, --log and --log-level.
//
// # Run
//
// [Run] runs a workflow spec with kamasimple.Run, with every proc kamalib
// registers. The spec is the argument of run, else run.spec of the config,
// which defaults to kama.yaml in the working directory.
//
// # Bump-libver
//
// [BumpLibver] cuts a release of a Go module. It finds the version by its
// mark: the string spec tagged //kama:textmod <id>, format="ver" in the
// packages of the module, with the id libver by default. A workflow graph
// built in code runs the textmod generator of kamalib in inspect mode and
// reads the current version from the records its Proc keeps.
// [BumpVersion] computes the new version in Go. After every check, another
// graph runs textmod with a template setting the new version and copies
// the file down through the formatter of the overlay.
//
// The flags give the new version:
//
//	--target major|minor|patch|extra   increment that component, reset the
//	                                   lower ones to 0, keep the pre-release
//	--target prerelease                increment the last identifier of the
//	                                   pre-release when it is a number, else
//	                                   append .1; the result is tagged, a
//	                                   development version too
//	--target rc                        set the pre-release to the next
//	                                   release candidate: rc.N+1 after rc.N,
//	                                   else rc.1; the result is tagged
//	--release                          drop the pre-release and the build
//	                                   metadata, after --target if given
//	--set <version>                    give the new version instead
//
// The release then follows these steps, every check running before the
// first change:
//
//  1. Require the repository root, a clean work tree, a branch, and the tag
//     absent locally and, unless --skip-push, on the remote. Refuse to run
//     when HEAD or its parent is a release commit of the module whose tag is
//     missing or, unless --skip-push, not on the remote.
//  2. Rewrite the version. Commit "👷: start <tag> development cycle" for a
//     development version that neither --target prerelease nor --target rc
//     produced, else
//     commit the release and tag it <module>/<version>, or <version> for
//     the root module. The subject of the release commit is
//     "🔖: release <tag>" for a final release, "🔖: release candidate <tag>"
//     for a pre-release whose first identifier is rc or rc and a number,
//     such as rc.1 or rc2.1, and "🔖: experimental <tag>" for every other
//     pre-release.
//  3. After a final release, rewrite the version to the next development
//     version, the patch incremented with the devel suffix or --next, and
//     commit "👷: start <tag> development cycle".
//  4. Push the branch and the tag to the remote in one atomic push unless
//     --skip-push.
//
// --dry-run prints the versions and the steps and changes nothing. It
// checks nothing in the repository and contacts no remote. --no-commit only
// rewrites the version and excludes --next. --id, --devel-suffix, --remote
// and --skip-push override the config. The devel suffix, the id and the
// remote must not be empty.
//
// # When a step fails
//
// A failing step stops the run, and [BumpLibver] undoes nothing. Its result
// lists the steps done in Done. The command prints the steps done and not
// done, the commands that finish the run by hand and the commands that undo
// it by hand. A failed push leaves both commits and the tag local, and the
// report suggests
//
//	git push --atomic origin main refs/tags/v0.1.0
//
// to finish, or
//
//	git tag -d v0.1.0
//	git reset --hard HEAD~2
//
// to undo. The push is atomic, so the branch and the tag reach the remote
// together or not at all. A rerun before either refuses to start, since HEAD
// or its parent is then a release commit whose tag is missing or not on the
// remote. The check looks no further back than the parent of HEAD.
//
// Some runs, with the devel suffix devel:
//
//	current         flags                     new             tagged  next
//	v0.1.0-devel    --release                 v0.1.0          yes     v0.1.1-devel
//	v0.1.0-devel    --target minor --release  v0.2.0          yes     v0.2.1-devel
//	v0.1.0-devel    --target minor            v0.2.0-devel    no      none
//	v1.0.0-rc.1     --target prerelease       v1.0.0-rc.2     yes     none
//	v1.0.0-rc       --target prerelease       v1.0.0-rc.1     yes     none
//	v1.0.0-devel    --target prerelease       v1.0.0-devel.1  yes     none
//	v1.0.0-devel.1  --target prerelease       v1.0.0-devel.2  yes     none
//	v1.0.0-devel.2  --target rc               v1.0.0-rc.1     yes     none
//	v1.0.0-rc.1     --target rc               v1.0.0-rc.2     yes     none
//	v1.2.3          --target extra            v1.2.3.1        yes     v1.2.4.0-devel
//
// # Configuration
//
// [LoadConfig] merges defaults < config file < environment < explicitly
// set flags. Each layer is a [ConfigPartial], the partial variant the
// partial generator of kamalib derives from [Config], and the layers merge
// through its Merge method. The config file is $KAMA_CONF or config.yaml,
// config.yml or config.json under os.UserConfigDir()/kama, the first
// present. A key of the file that names no field is warned about. A null
// value, such as a key without a value or a section whose keys are all
// commented out, counts as absent and keeps the lower layer. The
// variables of the environment are named by the env and envPrefix tags of
// Config with the prefix KAMA_. KAMA_BUMP_LIBVER_REMOTE sets the remote.
//
// --allow-type-errors of run, run.allow_type_errors of the config or
// KAMA_RUN_ALLOW_TYPE_ERRORS sets allow_type_errors in the defaults of the
// spec. A step setting allow_type_errors itself keeps its own value.
//
// # Generated code
//
// The workflow of kamacli/kama.yaml generates ConfigPartial with its flag
// methods and writes the field tree of Config into the help text of the
// config subcommand. Regenerate after changing Config:
//
//	go generate ./kama
//
// in kamacli. The go:generate directive of doc.go runs kama-simple of
// kamalib. kama itself needs the generated files to build. The spec sets
// allow_type_errors in its defaults, so a renamed or removed field of
// Config, or a deleted generated file, regenerates while the package does
// not type-check. The run warns about the errors of the hand-written code,
// which then needs its uses fixed.
package kama

//go:generate go run github.com/ngicks/kama/kamalib/cmd/kama-simple -C ..
