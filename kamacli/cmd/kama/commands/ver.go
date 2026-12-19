package commands

import "github.com/spf13/cobra"

func verCmd(parent *cobra.Command, flagConfig *string) {
	cmd := &cobra.Command{
		Use:   "ver",
		Short: "List and bump the versions of the Go modules of a repository",
		Long: `ver lists and bumps the versions of the Go modules of a git repository.

A module carries its version in its mark: the string spec tagged
//kama:textmod <id>, format="ver" in the packages of the module (--id or
ver.id, default libver). The first tagged spec in package path, file name and
position order is the version; another spec tagged with the id is warned
about. A module is tagged <module-dir>/<version>, where <module-dir> is the
directory of the module relative to the top level of the repository, or
<version> for the module at the top level.

Without <module-dir>, ver looks for go.mod below the working directory, or the
directory -C names, down to --max-depth directories (default 10). It skips
vendor, testdata and directories whose name starts with a dot or an
underscore. Modules come dependencies first, ties by directory: a module
depends on the modules found whose module path its go.mod requires.`,
	}

	verLsCmd(cmd, flagConfig)
	verBumpCmd(cmd, flagConfig)

	parent.AddCommand(cmd)
}
