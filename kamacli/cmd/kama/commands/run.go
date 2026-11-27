package commands

import (
	"github.com/spf13/cobra"

	simplecli "github.com/ngicks/kama/kamalib/kamasimple/cli"

	"github.com/ngicks/kama/kamacli/kama"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

func runCmd(parent *cobra.Command, flagConfig *string) {
	var flagVerbose bool

	cmd := &cobra.Command{
		Use:   "run [spec]",
		Short: "Run a workflow spec",
		Long: `run builds the graph of a workflow spec and runs its steps with the procs
kamalib ships. The steps read and write the project in the working directory;
-C changes to another directory first, and the spec path is resolved after
that change.

The spec is the argument, else run.spec of the config. run.spec defaults to
kama.yaml. Its extension gives the format: .yaml, .yml, .json or .toml.

Warnings, such as unknown keys of the spec, are printed to stderr and do not
fail the run. -v prints the progress of every step too.`,
		Example: `  kama run
  kama run -v gen/kama.yaml
  kama -C kamalib run`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRun(cmd, args, *flagConfig, flagVerbose)
		},
	}

	cmd.Flags().BoolVarP(&flagVerbose, "verbose", "v", false, "print the progress of every step")

	parent.AddCommand(cmd)
}

func runRun(cmd *cobra.Command, args []string, flagConfig string, flagVerbose bool) error {
	cfg, warnings, err := kama.LoadConfig(kama.LoadConfigOption{Path: flagConfig})
	if err != nil {
		return err
	}

	cli.Warnings(cmd.ErrOrStderr(), warnings)

	var spec string
	if len(args) > 0 {
		spec = args[0]
	}

	return kama.Run(cmd.Context(), cfg, kama.RunOption{
		Spec:     spec,
		Progress: simplecli.Progress(cmd.ErrOrStderr(), flagVerbose),
	})
}
