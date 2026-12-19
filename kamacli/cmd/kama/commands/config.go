package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/kama"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

// configLongFmt documents the resolved-config shape so users can write
// --format templates without reading the source. The %s is filled with the
// shared template-helper docs (cli.TemplateFuncHelp).
//
// The workflow of kama.yaml writes the field tree of kama.Config between the
// line ending in "this shape:" and the line starting with "Use the Go field
// names". Regenerate instead of editing the tree by hand.
//
//nolint:lll // the generated field tree is as wide as its columns
//kama:textmod config_help
const configLongFmt = `config loads every layer (defaults < file < environment), and prints the
fully-resolved configuration. With no flags it prints indented JSON; with
--format it renders a Go text/template against the config value instead.

The value passed to --format has this shape:
  Config
  ├─ .Run  RunConfig                       # Run configures run.                                                    (run)
  │   ├─ .Spec             string          #   Spec is the spec run reads without an argument.                      (run.spec)
  │   └─ .AllowTypeErrors  bool            #   AllowTypeErrors sets allow_type_errors in the defaults of the spec.  (run.allow_type_errors)
  └─ .Ver  VerConfig                       # Ver configures ver.                                                    (ver)
      ├─ .Id           string              #   Id is the textmod id tagging the version.                            (ver.id)
      ├─ .DevelSuffix  string              #   DevelSuffix is the pre-release of a devel version.                   (ver.devel_suffix)
      ├─ .Remote       string              #   Remote is the git remote pushed to.                                  (ver.remote)
      ├─ .SkipPush     bool                #   SkipPush keeps commits and tags local.                               (ver.skip_push)
      └─ .Exclude      []string            #   Exclude lists path.Match patterns over module directories, slash     (ver.exclude)
          └─ index .Ver.Exclude i  string  #     element i; range .Ver.Exclude                                      (ver.exclude[i])
Use the Go field names in --format (e.g. {{.Run.Spec}}); the default JSON
output uses the keys shown in parentheses. The template also sees these
helper functions:

%s`

const configExample = `  kama config
  kama config --format '{{.Ver.Remote}}'
  kama config --format '{{ json .Run }}'`

func configCmd(parent *cobra.Command, flagConfig *string) {
	var flagFormat string

	cmd := &cobra.Command{
		Use:               "config",
		Short:             "Print the resolved configuration",
		Long:              fmt.Sprintf(configLongFmt, cli.TemplateFuncHelp()),
		Example:           configExample,
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runConfig(cmd, args, *flagConfig, flagFormat)
		},
	}

	cmd.Flags().StringVarP(
		&flagFormat,
		"format",
		"f",
		"",
		"Go text/template rendered against the resolved config instead of JSON",
	)

	parent.AddCommand(cmd)
}

func runConfig(cmd *cobra.Command, _ []string, flagConfig, flagFormat string) error {
	cfg, warnings, err := kama.LoadConfig(kama.LoadConfigOption{Path: flagConfig})
	if err != nil {
		return err
	}

	cli.Warnings(cmd.ErrOrStderr(), warnings)

	// cmd.Println would route to stderr.
	return cli.RenderConfig(cmd.OutOrStdout(), cfg, flagFormat)
}
