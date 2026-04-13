package ssh

import (
	"context"
	"io"
	"os"
	"os/exec"
)

// Runner abstracts os/exec for testability. Production code
// uses DefaultRunner; tests inject a fake.
type Runner interface {
	// Run executes a command and returns combined output.
	Run(ctx context.Context, name string, args ...string) (
		[]byte, error,
	)

	// Interactive executes a command connected to the
	// terminal (stdin/stdout/stderr attached).
	Interactive(ctx context.Context, name string, args ...string) error

	// Start begins a command without waiting. Caller must
	// close the returned io.Closer to release resources.
	Start(ctx context.Context, name string, args ...string) (
		io.Closer, error,
	)
}

// DefaultRunner delegates to os/exec.
type DefaultRunner struct{}

func (DefaultRunner) Run(
	ctx context.Context, name string, args ...string,
) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).
		CombinedOutput()
}

func (DefaultRunner) Interactive(
	ctx context.Context, name string, args ...string,
) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

type closerCmd struct{ cmd *exec.Cmd }

func (c *closerCmd) Close() error {
	if c.cmd.Process == nil {
		return nil
	}
	_ = c.cmd.Process.Kill()
	// Reap the process to avoid zombies. If it already
	// exited, Wait returns a non-nil error we can ignore.
	_ = c.cmd.Wait()
	return nil
}

func (DefaultRunner) Start(
	ctx context.Context, name string, args ...string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &closerCmd{cmd: cmd}, nil
}
