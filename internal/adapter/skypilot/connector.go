package skypilot

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*skyConnector)(nil)

// skyConnector implements Connector by shelling out to sky/ssh.
type skyConnector struct {
	cluster string
	run     runner
}

func (c *skyConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	stdout, stderr, err := c.run.Run(
		ctx, "sky", "exec", c.cluster, "--", cmd,
	)
	if err != nil {
		return "", stderr, fmt.Errorf(
			"sky exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *skyConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	_, stderr, err := c.run.Run(
		ctx,
		"rsync", "-avz",
		local,
		c.cluster+":"+remote,
	)
	if err != nil {
		return fmt.Errorf(
			"rsync upload: %w\nstderr: %s", err, stderr,
		)
	}
	return nil
}

func (c *skyConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	_, stderr, err := c.run.Run(
		ctx,
		"rsync", "-avz",
		c.cluster+":"+remote,
		local,
	)
	if err != nil {
		return fmt.Errorf(
			"rsync download: %w\nstderr: %s", err, stderr,
		)
	}
	return nil
}

// processCloser kills the underlying process on Close.
type processCloser struct {
	cmd *exec.Cmd
}

func (pc *processCloser) Close() error {
	if pc.cmd.Process != nil {
		return pc.cmd.Process.Kill()
	}
	return nil
}

func (c *skyConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	binding := fmt.Sprintf(
		"%d:localhost:%d", localPort, remotePort,
	)
	cmd := exec.CommandContext(
		ctx, "ssh",
		"-L", binding,
		c.cluster,
		"-N",
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("ssh forward: %w", err)
	}
	return &processCloser{cmd: cmd}, nil
}

// CanForward reports true: Forward opens an `ssh -L` local
// forward onto the cluster.
func (c *skyConnector) CanForward() bool { return true }

// SSHConfig is alias-only: `sky launch` writes an ssh_config
// entry named after the cluster (user, key, proxy included), so
// Host is the alias and User stays empty; every ssh builder then
// emits the bare alias instead of "@cluster".
func (c *skyConnector) SSHConfig() *poddomain.SSHConfig {
	return &poddomain.SSHConfig{
		Host: c.cluster,
	}
}

var _ poddomain.PortForwarder = (*skyConnector)(nil)
