package commands

import (
	"github.com/ngicks/option/und"
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/kama"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

type bumpLibverFlags struct {
	target   string
	release  bool
	set      string
	next     string
	dryRun   bool
	noCommit bool
}

func bumpLibverCmd(parent *cobra.Command, flagConfig *string) {
	var flags bumpLibverFlags

	cmd := &cobra.Command{
		Use:   "bump-libver [flags] [<submodule-dir>]",
		Short: "Cut a release of a Go module by its tagged version",
		Long: `bump-libver cuts a release of a Go module of the repository.

It finds the version of the module by its mark: the string spec tagged
//kama:textmod <id>, format="ver" in the packages of the module (--id,
default libver). <submodule-dir> is the directory of the module relative to
the repository root; empty means the root module. The first tagged spec in
package path, file name and position order is the version; another spec
tagged with the id is warned about.

The new version comes from the current one:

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
  --set <version>
      gives the new version instead.

Run it from the repository root, or point -C at it. It requires a clean work
tree, a branch, and the tag absent locally and, unless --skip-push is given,
on the remote. It refuses to run when HEAD or its parent is a release commit
of the module whose tag is missing or, when pushing, not on the remote: an
earlier run stopped there, and the message tells how to finish it. Then it:

  1. rewrites the version to the new version;
  2. commits "👷: start <tag> development cycle" when the new version is a
     development version (its pre-release is the devel suffix, or starts
     with the suffix and a dot) and --target is neither prerelease nor rc,
     or else commits the release and tags it with an annotated tag
     <submodule-dir>/<version>, or <version> for the root module. The
     subject of the commit is "🔖: release <tag>" for a final release,
     "🔖: release candidate <tag>" for a pre-release whose first identifier
     is rc or rc and a number, such as rc.1 or rc2.1, and
     "🔖: experimental <tag>" for every other pre-release;
  3. after a final release (no pre-release), rewrites the version to the
     next development version, the patch incremented with the devel suffix
     or --next, and commits "👷: start <tag> development cycle";
  4. pushes the branch and the tag to the remote (--remote, default origin)
     in one atomic push, unless --skip-push is given.

When a step fails, bump-libver stops and undoes nothing. It prints the steps
done and not done, the commands that finish the run by hand, such as
"git push --atomic origin main refs/tags/v1.2.0", and the commands that undo
it, such as "git tag -d v1.2.0" and "git reset --hard HEAD~2". Run one set or
the other before running bump-libver again.

The devel suffix, the id and the remote must not be empty.

--dry-run prints the versions and the steps and changes nothing; it checks
nothing in the repository and contacts no remote. --no-commit only rewrites
the version, without requiring a clean work tree, and excludes --next.`,
		Example: `  kama bump-libver --release
  kama bump-libver --target minor --release kamacli
  kama bump-libver --target prerelease --skip-push sub
  kama bump-libver --target rc kamacli
  kama bump-libver --dry-run --set v1.0.0 --next v1.1.0-devel`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveFilterDirs
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBumpLibver(cmd, args, *flagConfig, flags)
		},
	}

	cmd.Flags().StringVar(
		&flags.target,
		"target",
		"",
		"what to bump: major, minor, patch, extra, prerelease or rc",
	)
	cmd.Flags().BoolVar(&flags.release, "release", false, "drop the pre-release and build metadata")
	cmd.Flags().StringVar(&flags.set, "set", "", "new version, instead of --target and --release")
	cmd.Flags().StringVar(
		&flags.next,
		"next",
		"",
		"development version after a final release (default: patch+1 with the devel suffix)",
	)
	cmd.Flags().
		BoolVar(&flags.dryRun, "dry-run", false, "print the versions and steps; change nothing")
	cmd.Flags().BoolVar(
		&flags.noCommit,
		"no-commit",
		false,
		"only rewrite the version; no commit, tag, next version or push",
	)

	// The flags of the config layer: runBumpLibver reads the ones set back
	// through FromFlagSet. RegisterFlags keeps nothing of its receiver.
	(&kama.BumpLibverConfigPartial{}).RegisterFlags(cmd.Flags(), "")

	_ = cmd.RegisterFlagCompletionFunc(
		"target",
		cobra.FixedCompletions(
			[]string{"major", "minor", "patch", "extra", "prerelease", "rc"},
			cobra.ShellCompDirectiveNoFileComp,
		),
	)

	parent.AddCommand(cmd)
}

func runBumpLibver(
	cmd *cobra.Command,
	args []string,
	flagConfig string,
	flags bumpLibverFlags,
) error {
	target, err := kama.ParseTarget(flags.target)
	if err != nil {
		return err
	}

	var fromFlags kama.BumpLibverConfigPartial
	if err := fromFlags.FromFlagSet(cmd.Flags(), ""); err != nil {
		return err
	}

	cfg, warnings, err := kama.LoadConfig(kama.LoadConfigOption{
		Path:  flagConfig,
		Flags: kama.ConfigPartial{BumpLibver: und.Defined(fromFlags)},
	})
	if err != nil {
		return err
	}

	cli.Warnings(cmd.ErrOrStderr(), warnings)

	var module string
	if len(args) > 0 {
		module = args[0]
	}

	res, err := kama.BumpLibver(cmd.Context(), kama.BumpLibverOption{
		Module:   module,
		Target:   target,
		Release:  flags.release,
		Set:      flags.set,
		Next:     flags.next,
		DryRun:   flags.dryRun,
		NoCommit: flags.noCommit,
		Config:   cfg.BumpLibver,
	})

	cli.Warnings(cmd.ErrOrStderr(), res.Warnings)

	if err != nil {
		if len(res.Done) > 0 {
			cli.BumpLibverStopped(cmd.ErrOrStderr(), res)
		}

		return err
	}

	cli.BumpLibver(cmd.OutOrStdout(), res)

	return nil
}
