package daytona

import (
	"context"
	"fmt"
	"io"
	"os/exec"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*daytonaConnector)(nil)

// daytonaConnector implements Connector via Daytona's native
// SSH gateway.
type daytonaConnector struct {
	workspace string
	run       runner
}

func (c *daytonaConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	stdout, stderr, err := c.run.Run(
		ctx, "daytona",
		"workspace", "exec", c.workspace, "--", cmd,
	)
	if err != nil {
		return "", stderr, fmt.Errorf(
			"daytona exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *daytonaConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	_, stderr, err := c.run.Run(
		ctx, "daytona",
		"workspace", "cp", local,
		c.workspace+":"+remote,
	)
	if err != nil {
		return fmt.Errorf(
			"daytona cp upload: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

func (c *daytonaConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	_, stderr, err := c.run.Run(
		ctx, "daytona",
		"workspace", "cp",
		c.workspace+":"+remote, local,
	)
	if err != nil {
		return fmt.Errorf(
			"daytona cp download: %w\nstderr: %s",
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
		return pc.cmd.Process.Kill()
	}
	return nil
}

// Forward delegates to the daytona CLI.
//
// BROKEN against Daytona CLI v0.205.1: `daytona workspace forward`
// does not exist. The CLI was rebuilt around sandboxes and the whole
// `workspace` noun is gone, so every command this adapter shells out
// to fails with "unknown command". Verified against an installed
// v0.205.1, not inferred.
//
// There is no local port-forward in the new CLI at all. The nearest
// is `daytona preview-url`, which returns a signed REMOTE url for a
// sandbox port — the opposite of a loopback forward, and something
// ADR-014's no-public-ports rule would have to rule on before it
// could carry a view.
//
// CanForward therefore advertises a capability this adapter cannot
// deliver on that CLI. The bind address is moot until the adapter is
// ported; when it is, confirm it binds loopback, because the docker
// adapter's forward accepted LAN connections until it was pinned
// (see listenAddress in the docker adapter).
func (c *daytonaConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	cmd := exec.CommandContext(
		ctx, "daytona",
		"workspace", "forward",
		c.workspace,
		fmt.Sprintf(
			"%d:%d", localPort, remotePort,
		),
	)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf(
			"daytona forward: %w", err,
		)
	}
	return &processCloser{cmd: cmd}, nil
}

// CanForward reports true: Forward runs `daytona workspace
// forward`, which binds the local port.
func (c *daytonaConnector) CanForward() bool { return true }

func (c *daytonaConnector) SSHConfig() *poddomain.SSHConfig {
	return &poddomain.SSHConfig{
		Host: c.workspace,
	}
}

var _ poddomain.PortForwarder = (*daytonaConnector)(nil)
