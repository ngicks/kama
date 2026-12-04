package commands

import (
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli"
	"github.com/ngicks/kama/kamacli/internal/versioninfo"
	"github.com/ngicks/kama/kamacli/kama/cli"
	"github.com/ngicks/kama/kamalib"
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
	cli.Version(
		cmd.OutOrStdout(),
		versioninfo.ReadVersionInfo(kamacli.Version()),
		kamalib.Version(),
	)

	return nil
}
