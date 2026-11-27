---
description: "A workflow Proc is one step and holds the state that outlives a run behind getters"
applyTo: ""
---

### A Proc is a step and outlives a run

A workflow `Proc` is one step of a graph.
`Spec.Build` constructs one Proc per step, and the graph keeps it as long as the graph lives, longer than a run.
An instance is the same step within one run. `Graph.Run` sets it up, drives it and drops it within the run.
Go code around the graph holds the Procs, so the state that outlives a run lives on the Proc.

#### Rules

- Put the state that outlives a run on the Proc behind getter methods.
  - The result of the last run belongs there, such as the records of a textmod step or the packages of a packages.load step.
  - A getter returns the value and a bool that tells whether a run has produced it.
- Put the state tied to one run on the instance.
  - The reporter, buffers and intermediate data belong there. They go away with the instance.
  - The instance hands its result to its Proc when its run succeeds. A run clears the result of the run before when it starts.
- Let the `AsInput` value of a step be state of the Proc when later steps share it.
  - A later step writing into that value then changes the state of the Proc, as steps staging files into the filesystem of an overlayfs.open step do.
- Keep no mutable state in package-level variables.
  - A constructor registered in a `workflow.Registry` returns a new Proc on each call.
- Release resources in `CleanUp`, such as an open filesystem. Keep the results that a caller reads after `Graph.Run` returns.
- Reach the Proc of a step through `Graph.Proc(step)` or `Graph.Nodes()`. Assert its concrete type to call its getters.

#### Why

- Go code that builds and runs a graph reads what a step read and wrote without a dedicated step that exports it.
- An instance is dropped after its run. A result kept only there is lost to every caller but the next step.
- One Proc per step gives each step its own state. Nothing needs a key per step.
- Package-level state leaks between graphs and between tests.

#### Shape

```go
type Proc struct {
	records Records
	ran     bool
}

func NewProc() workflow.Proc { return &Proc{} }

// Records returns the records of the last run, and false when no run has
// succeeded.
func (p *Proc) Records() (Records, bool) { return p.records, p.ran }

func (p *Proc) Instantiate(context.Context, bool) (workflow.Instance, error) {
	return &instance{proc: p}, nil
}

type instance struct {
	proc *Proc
	buf  []byte
}

func (i *instance) Run(ctx context.Context, r workflow.Reporter) error {
	i.proc.records, i.proc.ran = nil, false

	out, err := compute(ctx, i.buf, r)
	if err != nil {
		return err
	}

	i.proc.records, i.proc.ran = out, true

	return nil
}

func (i *instance) AsInput() Records { return i.proc.records }
```

A caller reads the state from the Proc of a step:

```go
g, err := spec.Build(ctx, workflow.DefaultRegistry)
// ...
err = g.Run(ctx, workflow.ProgressControl{})
// ...
p, _ := g.Proc("replace")
records, ok := p.(*textmod.Proc).Records()
```
