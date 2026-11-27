// Package commands wires the kama command tree.
package commands

import (
	"context"
	"log/slog"
	"os"

	"github.com/ngicks/go-common/contextkey"
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/internal/loggerfactory"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

func Execute(ctx context.Context) error {
	return rootCmd().ExecuteContext(ctx)
}

func rootCmd() *cobra.Command {
	var (
		logConfig   *loggerfactory.Config
		flagVersion bool
		flagConfig  string
		flagChdir   string
	)

	cmd := &cobra.Command{
		Use:   "kama",
		Short: "Run kamalib workflows and cut releases of Go modules",
		Long: `kama runs the workflow specs of kamalib and cuts releases of the Go modules
of a repository.

Configuration is read from one file, $KAMA_CONF or config.yaml, config.yml or
config.json under the user config directory (kama/ below $XDG_CONFIG_HOME on
Linux). The environment overrides the file, and explicitly set flags override
both. "kama config" prints the resolved configuration. KAMA_LOG_FORMAT and
KAMA_LOG_LEVEL set the log format and level unless --log or --log-level gives
one.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return preRunRoot(cmd, logConfig, flagChdir)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if flagVersion {
				return runVersion(cmd, args)
			}

			return runRoot(cmd, args)
		},
	}

	logConfig = loggerfactory.RegisterFlags(cmd)
	cmd.Flags().BoolVar(&flagVersion, "version", false, "alias for the version subcommand")
	cmd.PersistentFlags().
		StringVar(&flagConfig, "config", "", "config file path; overrides the default location")
	cmd.PersistentFlags().StringVarP(
		&flagChdir,
		"chdir",
		"C",
		"",
		"change to this directory before doing anything else",
	)

	versionCmd(cmd)
	configCmd(cmd, &flagConfig)
	runCmd(cmd, &flagConfig)
	bumpLibverCmd(cmd, &flagConfig)

	return cmd
}

func preRunRoot(cmd *cobra.Command, logConfig *loggerfactory.Config, chdir string) error {
	if err := loggerfactory.ReadEnv(logConfig, "kama", os.Environ()); err != nil {
		cli.Warnings(cmd.ErrOrStderr(), []error{err})
	}

	logger := loggerfactory.BuildLogger(logConfig)
	slog.SetDefault(logger)
	cmd.SetContext(contextkey.WithSlogLogger(cmd.Context(), logger))

	if chdir != "" {
		return os.Chdir(chdir)
	}

	return nil
}

func runRoot(cmd *cobra.Command, args []string) error {
	return cmd.Help()
}
