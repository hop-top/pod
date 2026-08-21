package docker

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks. The connector forwards without SSH, so it
// declares the capability explicitly.
var (
	_ poddomain.Connector     = (*dockerConnector)(nil)
	_ poddomain.PortForwarder = (*dockerConnector)(nil)
)

// dockerConnector implements Connector via docker exec/cp.
// Not SSH-capable; SSHConfig returns nil.
type dockerConnector struct {
	containerID string
	run         runner
}

func (c *dockerConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	stdout, stderr, err := c.run.Run(
		ctx, "docker", "exec",
		c.containerID, "sh", "-c", cmd,
	)
	if err != nil {
		return "", stderr, fmt.Errorf(
			"docker exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *dockerConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	dst := c.containerID + ":" + remote
	_, stderr, err := c.run.Run(
		ctx, "docker", "cp", local, dst,
	)
	if err != nil {
		return fmt.Errorf(
			"docker cp upload: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

func (c *dockerConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	src := c.containerID + ":" + remote
	_, stderr, err := c.run.Run(
		ctx, "docker", "cp", src, local,
	)
	if err != nil {
		return fmt.Errorf(
			"docker cp download: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

// processCloser kills the underlying process on Close.
type processCloser struct {
	cmd *exec.Cmd
}

// ForwardPID reports the socat process carrying the forward, so a
// later command can stop a tunnel this process did not open. Without
// it the forward outlives `pod start` and holds the local port.
func (pc *processCloser) ForwardPID() int {
	if pc.cmd == nil || pc.cmd.Process == nil {
		return 0
	}
	return pc.cmd.Process.Pid
}

func (pc *processCloser) Close() error {
	if pc.cmd.Process != nil {
		_ = pc.cmd.Process.Kill()
		return pc.cmd.Wait()
	}
	return nil
}

func (c *dockerConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	// Use socat to forward traffic from localPort to the
	// container's remotePort via docker exec.
	cmd := exec.CommandContext(
		ctx, "socat",
		fmt.Sprintf(
			"TCP-LISTEN:%d,fork,reuseaddr",
			localPort,
		),
		fmt.Sprintf(
			"EXEC:'docker exec -i %s socat STDIO TCP:localhost\\:%d'",
			c.containerID, remotePort,
		),
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf(
			"docker forward (socat): %w", err,
		)
	}
	return &processCloser{cmd: cmd}, nil
}

// CanForward reports true: Forward binds a real local port with
// socat, independently of SSH.
func (c *dockerConnector) CanForward() bool { return true }

func (c *dockerConnector) SSHConfig() *poddomain.SSHConfig {
	return nil
}
