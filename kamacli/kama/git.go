package kama

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/ngicks/opiter"
)

// Git runs git with args in dir and returns its standard output.
type Git func(ctx context.Context, dir string, args ...string) (string, error)

// ExecGit returns the Git running the git executable found in PATH, with
// env appended to the environment of the process.
func ExecGit(env ...string) Git {
	return func(ctx context.Context, dir string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir

		if len(env) > 0 {
			cmd.Env = append(cmd.Environ(), env...)
		}

		var stdout, stderr bytes.Buffer

		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			return stdout.String(), commandError("git", args, err, stderr.String())
		}

		return stdout.String(), nil
	}
}

// Go runs the go command with args in dir, with env appended to the
// environment of the process, and returns its standard output.
type Go func(ctx context.Context, dir string, env []string, args ...string) (string, error)

// ExecGo returns the Go running the go executable found in PATH.
func ExecGo() Go {
	return func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), env...)

		var stdout, stderr bytes.Buffer

		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			return stdout.String(), commandError("go", args, err, stderr.String())
		}

		return stdout.String(), nil
	}
}

// commandError wraps the error of a command. The standard error of the
// command follows on the next lines, indented, since tools such as the go
// command write several lines that read poorly glued after a colon.
func commandError(name string, args []string, err error, stderr string) error {
	stderr = strings.TrimSpace(stderr)
	if stderr == "" {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}

	indented := opiter.StringsLines(stderr).
		Map(func(l string) string { return "  " + l }).
		CollectSlice()

	return fmt.Errorf(
		"%s %s: %w:\n%s",
		name,
		strings.Join(args, " "),
		err,
		strings.TrimRight(strings.Join(indented, ""), "\n"),
	)
}
