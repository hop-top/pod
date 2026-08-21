package sshonly

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*sshConnector)(nil)

// runner abstracts command execution for testability.
type runner interface {
	Run(
		ctx context.Context,
		name string,
		args ...string,
	) (stdout, stderr string, err error)
}

// execRunner is the default runner backed by os/exec.
type execRunner struct{}

func (execRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return out.String(), errBuf.String(), err
}

// sshConnector implements poddomain.Connector over SSH.
type sshConnector struct {
	cfg poddomain.SSHConfig
	run runner
}

func newSSHConnector(
	cfg poddomain.SSHConfig, r runner,
) *sshConnector {
	if r == nil {
		r = execRunner{}
	}
	return &sshConnector{cfg: cfg, run: r}
}

// sshBaseArgs returns common SSH flags.
func (c *sshConnector) sshBaseArgs() []string {
	args := []string{
		"-p", fmt.Sprintf("%d", c.cfg.Port),
	}
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	return args
}

// sshTarget returns user@host.
func (c *sshConnector) sshTarget() string {
	return fmt.Sprintf("%s@%s", c.cfg.User, c.cfg.Host)
}

func (c *sshConnector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	args := c.sshBaseArgs()
	args = append(args, c.sshTarget(), cmd)
	return c.run.Run(ctx, "ssh", args...)
}

func (c *sshConnector) Upload(
	ctx context.Context, local, remote string,
) error {
	args := []string{
		"-P", fmt.Sprintf("%d", c.cfg.Port),
	}
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	dst := fmt.Sprintf("%s:%s", c.sshTarget(), remote)
	args = append(args, local, dst)

	_, stderr, err := c.run.Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf("scp upload: %s: %w", stderr, err)
	}
	return nil
}

func (c *sshConnector) Download(
	ctx context.Context, remote, local string,
) error {
	args := []string{
		"-P", fmt.Sprintf("%d", c.cfg.Port),
	}
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	src := fmt.Sprintf("%s:%s", c.sshTarget(), remote)
	args = append(args, src, local)

	_, stderr, err := c.run.Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf("scp download: %s: %w", stderr, err)
	}
	return nil
}

// fwdCloser wraps a cancel func as io.Closer.
type fwdCloser struct{ cancel context.CancelFunc }

func (f *fwdCloser) Close() error {
	f.cancel()
	return nil
}

func (c *sshConnector) Forward(
	ctx context.Context, localPort, remotePort int,
) (io.Closer, error) {
	fwd := fmt.Sprintf(
		"%d:localhost:%d", localPort, remotePort,
	)
	args := c.sshBaseArgs()
	args = append(args, "-L", fwd, c.sshTarget(), "-N")

	fwdCtx, cancel := context.WithCancel(ctx)

	go func() {
		// Best-effort; caller closes to stop forwarding.
		_, _, _ = c.run.Run(fwdCtx, "ssh", args...)
	}()

	return &fwdCloser{cancel: cancel}, nil
}

// CanForward reports true: Forward opens an `ssh -L` local
// forward.
func (c *sshConnector) CanForward() bool { return true }

func (c *sshConnector) SSHConfig() *poddomain.SSHConfig {
	cfg := c.cfg
	return &cfg
}

var _ poddomain.PortForwarder = (*sshConnector)(nil)
