package commands

import (
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/internal/libver"
	"github.com/ngicks/kama/kamacli/internal/versioninfo"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

func versionCmd(parent *cobra.Command) {
	cmd := &cobra.Command{
		Use:               "version",
		Short:             "Print version information",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE:              runVersion,
	}

	parent.AddCommand(cmd)
}

func runVersion(cmd *cobra.Command, args []string) error {
	cli.Version(cmd.OutOrStdout(), versioninfo.ReadVersionInfo(libver.Version))

	return nil
}
