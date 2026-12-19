// Package kama is the service behind the kama binary.
//
// The binary has these subcommands:
//
//	kama run [spec]                      run a workflow spec
//	kama ver ls [flags] [<module>...]    list the Go modules and their
//	                                     versions
//	kama ver bump [flags] [<module>...]  bump, release and push the
//	                                     versions of Go modules,
//	                                     dependencies first
//	kama config [--format tmpl]          print the resolved configuration
//	kama version                         print the versions of kamacli and
//	                                     kamalib, the Go version and the
//	                                     build flags
//
// The global flags are -C/--chdir, --config, --log and --log-level.
//
// # Run
//
// [Run] runs a workflow spec with kamasimple.Run, with every proc kamalib
// registers. The spec is the argument of run, else run.spec of the config,
// which defaults to kama.yaml in the working directory.
//
// # Ver
//
// [VerLs] and [VerBump] work on the Go modules below a base directory, the
// working directory by default. Without module directories they walk the
// base directory for go.mod, down to ten directories, skipping vendor,
// testdata and directories starting with a dot or an underscore. The walk,
// go.mod and the input document are read through an [os.Root] opened on
// the base directory. textmod reads and writes the version mark through
// its own overlay on the module directory.
// A module depends on the modules found whose module path its go.mod
// requires, and modules are handled dependencies first, ties by directory.
//
// Both leave out a module whose module path cannot be fetched over the
// network, such as a test fixture declaring example.invalid/suite. Such a
// path fails module.CheckPath, the top-level name of its host is invalid,
// test, example or localhost, or its host is example.com, example.org,
// example.net or a subdomain of one. Both leave out a module whose
// directory matches a path.Match pattern of ver.exclude, matched against
// the whole directory relative to the base directory. An excluded module
// is never listed, selected or pinned and is no dependency of another.
// Naming one explicitly gives a warning. Its files still do not count as
// changes of a module that contains it.
//
// A module carries its version in its mark: the string spec tagged
// //kama:textmod <id>, format="ver" in the packages of the module, with the
// id libver by default. A workflow graph built in code runs the textmod
// generator of kamalib in inspect mode and reads the version from the
// records its Proc keeps. The tags of a module are <dir>/<version>, where
// <dir> is the directory of the module relative to the top level of the
// repository, or <version> for the root module. The version of a module is
// the greater of its mark and its highest tag.
//
// [VerLs] lists every module with its mark, its highest tag, its in-repo
// dependencies and whether it is updated: whether its directory changed
// since its highest tag, leaving out the file of the mark, which ver bump
// rewrites to the next development version after a final release. A module
// without a tag is updated. [MarshalVerDoc] writes the list as a JSON
// document keyed by module directory, the same shape [VerBump] reads as
// input:
//
//	{
//	  "kamaruntime": {"update": true},
//	  "kamalib": {
//	    "ver": "v0.1.1-devel",
//	    "ver_src": "v0.1.1-devel",
//	    "ver_vcs": "v0.1.0",
//	    "update": true,
//	    "deps": ["kamaruntime"]
//	  }
//	}
//
// An input entry with a ver and without "update": true sets that version.
// An entry without a ver or with "update": true is bumped by the flags.
//
// [VerBump] bumps the given modules, the modules of the input document, or
// every updated module with a mark and its dependents with a mark. The
// flags give the new version, unless an input entry gives it:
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
//
// [BumpVersion] computes the new version in Go. After every check of every
// module, the run follows these steps for each module:
//
//  1. Pin each in-repo dependency bumped earlier in the run at its new tag
//     or its last commit, each dependency whose highest tag is greater than
//     the version required at that tag, and each dependency without a mark
//     that changed at its last commit: one go get naming every pin and one
//     go mod tidy with GOWORK=off, then one commit "📦(<module>): pin <dep>
//     at <version>", which lists every pin, dependencies first, as in
//     "📦(c): pin a at v0.1.0, b at v0.2.0". A go mod tidy run between two
//     pins would see the other dependency at its old version. The pins
//     follow from the tags and go.mod, so a run continuing a stopped
//     one pins what the earlier run released.
//  2. Rewrite the version through another textmod graph, which copies the
//     file down through the formatter of the overlay. Commit "👷: start
//     <tag> development cycle" for a development version that neither
//     --target prerelease nor --target rc produced, else commit the release
//     and tag it. The subject of the release commit is "🔖: release <tag>"
//     for a final release, "🔖: release candidate <tag>" for a pre-release
//     whose first identifier is rc or rc and a number, such as rc.1 or
//     rc2.1, and "🔖: experimental <tag>" for every other pre-release.
//  3. After a final release, rewrite the version to the next development
//     version, the patch incremented with the devel suffix, and commit
//     "👷: start <tag> development cycle".
//  4. Push the branch and the tag to the remote in one atomic push unless
//     --skip-push.
//
// The checks require a clean work tree, a branch, and every tag absent
// locally and, unless --skip-push, on the remote. They refuse to run when
// HEAD or its parent is a release commit of a module whose tag is missing
// or, unless --skip-push, not on the remote.
//
// --dry-run prints the plan and changes nothing. It reads the local
// repository to plan, makes none of the checks before the first change and
// contacts no remote. --no-commit only rewrites the versions.
// --id, --devel-suffix, --remote and --skip-push override the config. The
// devel suffix, the id and the remote must not be empty.
//
// # When a step fails
//
// A failing step stops the run, and [VerBump] undoes nothing. Its result
// tells how many modules finished, and the stopped module lists the steps
// done in Done. The command prints the modules finished, the steps done and
// not done, the commands that finish the stopped module by hand, the
// commands that undo it by hand and the modules not started. A failed push
// leaves both commits and the tag local, and the report suggests
//
//	git push --atomic origin main refs/tags/v0.1.0
//
// to finish, or
//
//	git tag -d v0.1.0
//	git reset --hard HEAD~2
//
// to undo. The push is atomic, so the branch and the tag reach the remote
// together or not at all. A run before either refuses to start, also with
// nothing to bump, since HEAD or its parent is then a release commit of a
// module whose tag is missing or not on the remote. The check covers every
// module found and looks no further back than the parent of HEAD.
//
// The report ends with the commands that continue the run after the stopped
// module is finished or undone. They name the modules, since a run with
// nothing given no longer selects the unchanged dependents of a released
// dependency. Only an input document of explicit versions without
// "update": true can be given again as it is; an entry with "update": true
// would be bumped a second time.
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
// Config with the prefix KAMA_. KAMA_VER_REMOTE sets the remote.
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
