package commands

import (
	"fmt"

	"github.com/ngicks/option/und"
	"github.com/spf13/cobra"

	"github.com/ngicks/kama/kamacli/kama"
	"github.com/ngicks/kama/kamacli/kama/cli"
)

func verLsCmd(parent *cobra.Command, flagConfig *string) {
	var (
		flagFormat   string
		flagMaxDepth int
		flagId       string
		flagExclude  []string
	)

	cmd := &cobra.Command{
		Use:   "ls [flags] [<module-dir>...]",
		Short: "List the modules of the repository and their versions",
		Long: `ls lists the Go modules of the repository, dependencies first.

<module-dir> is a directory relative to the working directory. Without one, ls
lists every module found below the working directory, up to --max-depth
directories down. The walk skips vendor, testdata and directories whose name
starts with a dot or an underscore.

ls leaves out two kinds of modules:

  - a module whose module path cannot be fetched over the network: the path
    fails module.CheckPath, its first element has no dot, the top-level name
    of its host is invalid, test, example or localhost, or its host is
    example.com, example.org, example.net or a subdomain of one. Nothing can
    require such a module by version, so it has nothing to release.
  - a module whose directory matches a pattern of --exclude, or of ver.exclude
    in the config file. A pattern follows path.Match and matches the whole
    directory, slash-separated and relative to the working directory: tools
    matches the directory tools, and tools/* the directories one level below
    it.

An excluded module is never listed and is no dependency of another. Naming
one as <module-dir> warns and skips it. Its files still do not count as
changes of a module that contains it.

--format text, the default, prints one line per module in aligned columns:

  kamaruntime  -             tagged -       updated
  kamalib      v0.1.1-devel  tagged v0.1.0  updated  deps kamaruntime
  kamacli      v0.1.1-devel  tagged v0.1.0           deps kamalib

The columns are the directory, the version in the mark ("-" without one), the
highest tag ("-" without one), "updated" when the files of the module differ
from those at its highest tag, and the in-repo dependencies. A module without
a tag is updated. The file holding the version mark does not count, since ver
bump rewrites it to the next development version after a final release; the
files of the modules nested in a module do not count either.

--format json prints the document ver bump --input reads, with the keys in
the same order:

  {
    "kamaruntime": {"update": true},
    "kamalib": {
      "ver": "v0.1.1-devel",
      "ver_src": "v0.1.1-devel",
      "ver_vcs": "v0.1.0",
      "update": true,
      "deps": ["kamaruntime"]
    }
  }

A key is the directory of the module relative to the working directory, "."
for the module there. ver_src is the version in the mark, ver_vcs the highest
tag, and ver the greater of the two, or the one that exists. update is true
for a module listed as updated by the text form. deps lists the keys of the
in-repo dependencies. An empty or false member is left out.`,
		Example: `  kama ver ls
  kama ver ls --format json
  kama ver ls --exclude 'tools/*'
  kama -C kamalib ver ls .`,
		Args: cobra.ArbitraryArgs,
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return nil, cobra.ShellCompDirectiveFilterDirs
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runVerLs(cmd, args, *flagConfig, flagFormat, flagMaxDepth, flagId, flagExclude)
		},
	}

	cmd.Flags().StringVar(&flagFormat, "format", "text", "output format: text or json")
	cmd.Flags().IntVar(
		&flagMaxDepth,
		"max-depth",
		kama.DefaultMaxDepth,
		"how many directories down to look for go.mod",
	)
	cmd.Flags().StringVar(&flagId, "id", "", "textmod id tagging the version (default libver)")
	cmd.Flags().StringSliceVar(
		&flagExclude,
		"exclude",
		nil,
		"exclude modules whose directory matches the pattern",
	)

	_ = cmd.RegisterFlagCompletionFunc(
		"format",
		cobra.FixedCompletions([]string{"text", "json"}, cobra.ShellCompDirectiveNoFileComp),
	)

	parent.AddCommand(cmd)
}

func runVerLs(
	cmd *cobra.Command,
	args []string,
	flagConfig, format string,
	maxDepth int,
	id string,
	exclude []string,
) error {
	if format != "text" && format != "json" {
		return fmt.Errorf("unknown --format %q; want text or json", format)
	}

	var fromFlags kama.VerConfigPartial
	if cmd.Flags().Changed("id") {
		fromFlags.Id = und.Defined(id)
	}

	if cmd.Flags().Changed("exclude") {
		fromFlags.Exclude = und.Defined(exclude)
	}

	cfg, warnings, err := kama.LoadConfig(kama.LoadConfigOption{
		Path:  flagConfig,
		Flags: kama.ConfigPartial{Ver: und.Defined(fromFlags)},
	})
	if err != nil {
		return err
	}

	cli.Warnings(cmd.ErrOrStderr(), warnings)

	res, err := kama.VerLs(cmd.Context(), kama.VerLsOption{
		Modules:  args,
		MaxDepth: maxDepth,
		Id:       cfg.Ver.Id,
		Exclude:  cfg.Ver.Exclude,
	})

	cli.Warnings(cmd.ErrOrStderr(), res.Warnings)

	if err != nil {
		return err
	}

	if format == "json" {
		return cli.VerLsJson(cmd.OutOrStdout(), res)
	}

	cli.VerLs(cmd.OutOrStdout(), res)

	return nil
}
