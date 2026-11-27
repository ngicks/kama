package kama

import (
	"cmp"
	"context"

	"github.com/ngicks/kama/kamalib/kamasimple"
	"github.com/ngicks/kama/kamalib/workflow"
)

// RunOption configures Run.
type RunOption struct {
	// Spec is the workflow spec file. Empty means the spec of the config.
	Spec string
	// Progress receives the warnings and the progress of the steps.
	Progress workflow.ProgressControl
}

// Run runs a workflow spec with kamasimple.Run, with the procs kamalib
// registers in workflow.DefaultRegistry. The steps work in the working
// directory of the process. cfg.Run.AllowTypeErrors sets allow_type_errors
// in the defaults of the spec.
func Run(ctx context.Context, cfg Config, opt RunOption) error {
	return kamasimple.Run(ctx, kamasimple.Options{
		Spec:            cmp.Or(opt.Spec, cfg.Run.Spec),
		Progress:        opt.Progress,
		AllowTypeErrors: cfg.Run.AllowTypeErrors,
	})
}
