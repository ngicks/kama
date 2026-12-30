package commands

import (
	"github.com/ngicks/option/und"
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/kama"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

type verBumpFlags struct {
	target   string
	release  bool
	input    string
	maxDepth int
	dryRun   bool
	noCommit bool
}

func verBumpCmd(parent *cobra.Command, flagConfig *string) {
	var flags verBumpFlags

	cmd := &cobra.Command{
		Use:   "bump [flags] [<module-dir>...]",
		Short: "Bump, release and push the versions of modules, dependencies first",
		Long: `bump bumps the versions of Go modules of the repository, dependencies first,
and moves the requirements of the modules it bumps onto the versions their
in-repo dependencies have.

It bumps:

  <module-dir>...
      exactly those modules, relative to the working directory.
  nothing given
      every updated module with a mark (changed since its highest tag, or
      untagged; see kama ver ls), and every module with a mark that depends
      on one, directly or transitively.
  --input <json|path|->
      the modules of a version document, the shape kama ver ls --format json
      prints. A value starting with { is the document itself, - reads it from
      the standard input, and anything else is a path below the working
      directory. An entry without a ver, or with "update": true, is bumped
      by --target and --release, which it then requires; its ver is not
      used. Any other entry is set to its ver, unless the ver is the version
      of the module, the one in its mark or its highest tag: that entry is
      skipped. ver_src and ver_vcs are ignored, and deps is checked against
      go.mod with a warning. A key naming no module is an error. --input
      excludes <module-dir>. The document kama ver ls --format json prints
      marks the updated modules with "update": true, so feeding it back
      bumps those by the flags. An entry with "update": true is bumped again
      each time the document is given; do not give it again after a run
      that released the module.

A selected module without a mark is warned about and skipped. A module that
is not selected keeps its requirements.

bump leaves out the modules kama ver ls leaves out: a module whose module path
cannot be fetched over the network, and a module whose directory matches a
pattern of --exclude or ver.exclude. A pattern follows path.Match and matches
the whole directory relative to the working directory. An excluded module is
never selected, bumped or pinned. Naming one as <module-dir> or as a key of
--input warns and skips it.

The version a bump starts from is the greater of the version in the mark and
the highest tag. The new version comes from it:

  --target major|minor|patch|extra
      increments that component and resets every lower one to 0; extra on a
      version of three components appends .1. The pre-release is kept.
  --target prerelease
      increments the last dot-separated identifier of the pre-release when it
      is a non-negative integer, and appends .1 otherwise: rc.1 gives rc.2,
      and rc gives rc.1. A version without a pre-release is an error. The
      result is always released and tagged, a development version too:
      vX.Y.Z-devel gives the tagged vX.Y.Z-devel.1, and that gives the
      tagged vX.Y.Z-devel.2.
  --target rc
      sets the pre-release to the next release candidate: rc.N gives rc.N+1,
      and every other pre-release gives rc.1, so vX.Y.Z-devel and
      vX.Y.Z-devel.2 give vX.Y.Z-rc.1. The result is always released and
      tagged. A version without a pre-release is an error, and so is
      --release beside it.
  --release
      drops the pre-release and the build metadata, after --target if given.
      On vX.Y.Z-devel, --release alone gives vX.Y.Z.

A ver of --input is released and tagged unless its pre-release is exactly the
devel suffix.

Before the first change, bump checks for an unfinished run in every module
found (see below), then a clean work tree, a branch, and the tags absent
locally and, unless --skip-push is given, on the remote. Then for each
module it:

  1. pins its in-repo dependencies: runs one "go get <path>@<version>..."
     naming all of them and one "go mod tidy" with GOWORK=off in the module,
     and commits "📦(<module-dir>): pin <dep-dir> at <version>", with one
     "<dep-dir> at <version>" per dependency, dependencies first, separated
     by commas. Moving them together lets go mod tidy see every dependency
     at its new version. A dependency is pinned
     - at its new tag when it is bumped earlier in the run, or at the hash
       of its last commit when that bump made no tag;
     - at its highest tag when it has a mark, is not bumped in the run and
       the module requires a lower version. The tag must be on the remote;
     - at its last commit touching its files when it has no mark and those
       files changed after the commit the module requires it at, and that
       commit is on the remote branch.
     The pins follow from the tags and go.mod, so a run continuing a
     stopped one, or a later run of a dependent alone, pins what an earlier
     run released;
  2. rewrites the version and commits "👷: start <tag> development cycle"
     when the new version is a development version (its pre-release is the
     devel suffix, or starts with the suffix and a dot) and --target is
     neither prerelease nor rc, or else commits the release and tags it with
     an annotated tag. The subject of the commit is "🔖: release <tag>" for a
     final release, "🔖: release candidate <tag>" for a pre-release whose
     first identifier is rc or rc and a number, such as rc.1 or rc2.1, and
     "🔖: experimental <tag>" for every other pre-release;
  3. after a final release (no pre-release), rewrites the version to the
     next development version, the patch incremented with the devel suffix,
     and commits "👷: start <tag> development cycle";
  4. pushes the branch and the tag to the remote (--remote, default origin)
     in one atomic push, unless --skip-push is given.

go get fetches a pin from the remote, so --skip-push fails when a module pins
a dependency bumped in the same run. A pin to a tag that exists before the
run is fine with --skip-push. A stale requirement alone neither selects a
module nor makes it updated, and a module that is not selected keeps its
requirements.

An unfinished run: before the first change, and also when nothing is
selected, bump refuses to run while HEAD or its parent is a release commit
of any module found whose tag is missing or, unless --skip-push is given,
not on the remote. An earlier run stopped there, and the message tells how
to finish or undo it.

When a step fails, bump stops and undoes nothing. It prints the modules
finished (pushed, or committed locally with --skip-push), the steps of the
stopped module done and not done, the modules not started, the commands
that finish that module by hand and the command continuing the run after
them, and the commands that undo it and the command continuing the run
after them. An empty line separates these parts. The continuing command names
the modules: once a dependency is released, a run with nothing given no
longer selects its unchanged dependents.

Only a document whose entries all give a ver without "update": true can be
given again as it is: its modules at their version are skipped. Any other
run is continued by finishing or undoing the stopped module, then running
the printed command for the modules not started.

The devel suffix, the id and the remote must not be empty.

--dry-run prints the plan of every module and changes nothing. It reads the
local repository to plan, but makes none of the checks before the first
change and contacts no remote. --no-commit only rewrites
the versions, without requiring a clean work tree, and pins nothing.`,
		Example: `  kama ver bump --dry-run --target prerelease
  kama ver bump --release kamalib kamacli
  kama ver bump --target minor --release
  kama ver ls --format json > vers.json  # edit, then
  kama ver bump --input vers.json --target patch
  kama ver bump --input '{"kamacli": {"ver": "v1.0.0"}}'`,
		Args: cobra.ArbitraryArgs,
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveFilterDirs
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runVerBump(cmd, args, *flagConfig, flags)
		},
	}

	cmd.Flags().StringVar(
		&flags.target,
		"target",
		"",
		"what to bump: major, minor, patch, extra, prerelease or rc",
	)
	cmd.Flags().BoolVar(&flags.release, "release", false, "drop the pre-release and build metadata")
	cmd.Flags().StringVar(
		&flags.input,
		"input",
		"",
		"version document: JSON starting with {, - for stdin, or a file path",
	)
	cmd.Flags().IntVar(
		&flags.maxDepth,
		"max-depth",
		kama.DefaultMaxDepth,
		"how many directories down to look for go.mod",
	)
	cmd.Flags().
		BoolVar(&flags.dryRun, "dry-run", false, "print the plan of every module; change nothing")
	cmd.Flags().BoolVar(
		&flags.noCommit,
		"no-commit",
		false,
		"only rewrite the versions; no pin, commit, tag, next version or push",
	)

	// The flags of the config layer: runVerBump reads the ones set back
	// through FromPFlagSet. RegisterPFlags keeps nothing of its receiver.
	(&kama.VerConfigPartial{}).RegisterPFlags(cmd.Flags(), "")

	_ = cmd.RegisterFlagCompletionFunc(
		"target",
		cobra.FixedCompletions(
			[]string{"major", "minor", "patch", "extra", "prerelease", "rc"},
			cobra.ShellCompDirectiveNoFileComp,
		),
	)

	parent.AddCommand(cmd)
}

func runVerBump(cmd *cobra.Command, args []string, flagConfig string, flags verBumpFlags) error {
	target, err := kama.ParseTarget(flags.target)
	if err != nil {
		return err
	}

	var fromFlags kama.VerConfigPartial
	if err := fromFlags.FromPFlagSet(cmd.Flags(), ""); err != nil {
		return err
	}

	cfg, warnings, err := kama.LoadConfig(kama.LoadConfigOption{
		Path:  flagConfig,
		Flags: kama.ConfigPartial{Ver: und.Defined(fromFlags)},
	})
	if err != nil {
		return err
	}

	cli.Warnings(cmd.ErrOrStderr(), warnings)

	res, err := kama.VerBump(cmd.Context(), kama.VerBumpOption{
		Modules:  args,
		Input:    flags.input,
		Stdin:    cmd.InOrStdin(),
		Target:   target,
		Release:  flags.release,
		MaxDepth: flags.maxDepth,
		DryRun:   flags.dryRun,
		NoCommit: flags.noCommit,
		Config:   cfg.Ver,
	})

	cli.Warnings(cmd.ErrOrStderr(), res.Warnings)

	if err != nil {
		if stopped, _, ok := res.Stopped(); ok && (res.Finished > 0 || len(stopped.Done) > 0) {
			cli.VerBumpStopped(cmd.ErrOrStderr(), res)
		}

		return err
	}

	cli.VerBump(cmd.OutOrStdout(), res)

	return nil
}
