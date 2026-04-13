package launch

import (
	"context"
	"io"
	"os"
	"os/exec"
)

// Runner abstracts process execution for testability.
type Runner interface {
	// Run executes a command and returns combined output.
	Run(
		ctx context.Context,
		name string,
		args ...string,
	) ([]byte, error)

	// Interactive runs a command attached to the terminal.
	Interactive(
		ctx context.Context,
		name string,
		args ...string,
	) error

	// RunWithEnv runs an interactive command with extra
	// environment variables.
	RunWithEnv(
		ctx context.Context,
		env []string,
		name string,
		args ...string,
	) error

	// Start begins a command without waiting.
	Start(
		ctx context.Context,
		name string,
		args ...string,
	) (io.Closer, error)
}

// DefaultRunner delegates to os/exec.
type DefaultRunner struct{}

func (DefaultRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).
		CombinedOutput()
}

func (DefaultRunner) Interactive(
	ctx context.Context,
	name string,
	args ...string,
) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (DefaultRunner) RunWithEnv(
	ctx context.Context,
	env []string,
	name string,
	args ...string,
) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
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
	_ = c.cmd.Wait()
	return nil
}

func (DefaultRunner) Start(
	ctx context.Context,
	name string,
	args ...string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &closerCmd{cmd: cmd}, nil
}
