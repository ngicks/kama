package cli

import (
	"fmt"
	"io"
	"text/template"

	"github.com/ngicks/kama/kamacli/internal/templateutil"
	"github.com/ngicks/kama/kamacli/kama"
)

// TemplateFuncHelp returns the aligned help block for the helper functions
// available to a --format template. Command help embeds it so the docs
// cannot drift from templateutil.FuncMap.
func TemplateFuncHelp() string {
	return templateutil.FuncHelp()
}

// RenderConfig writes the resolved configuration to w.
//
// With format == "" it writes indented JSON. Otherwise format is parsed as a
// Go text/template and executed against cfg (field paths use the Go field
// names, e.g. {{.Run.Spec}}); it sees the shared templateutil.FuncMap
// helpers. Either form ends with a newline. A malformed or failing template
// is returned as an error attributed to the --format flag.
func RenderConfig(w io.Writer, cfg kama.Config, format string) error {
	if format != "" {
		tmpl, err := template.New("config").
			Funcs(templateutil.FuncMap()).
			Parse(format)
		if err != nil {
			return fmt.Errorf("--format: %w", err)
		}

		if err := tmpl.Execute(w, cfg); err != nil {
			return fmt.Errorf("--format: %w", err)
		}

		_, err = fmt.Fprintln(w)

		return err
	}

	s, err := templateutil.Json(cfg)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(w, s)

	return err
}

// Warnings writes each warning to w, one line each.
func Warnings(w io.Writer, warnings []error) {
	for _, warning := range warnings {
		fmt.Fprintf(w, "warning: %v\n", warning)
	}
}
