package e2b

import (
	"context"
	"fmt"
	"io"
	"os"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*e2bConnector)(nil)

// e2bConnector implements Connector via the E2B SDK/HTTP API.
// It is NOT SSH-capable; SSHConfig returns nil.
type e2bConnector struct {
	sandboxID string
	client    E2BClient
}

func (c *e2bConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	stdout, stderr, err := c.client.Exec(
		ctx, c.sandboxID, cmd,
	)
	if err != nil {
		return "", stderr, fmt.Errorf(
			"e2b exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *e2bConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	data, err := os.ReadFile(local)
	if err != nil {
		return fmt.Errorf(
			"e2b upload: read local: %w", err,
		)
	}
	if err := c.client.Upload(
		ctx, c.sandboxID, remote, data,
	); err != nil {
		return fmt.Errorf("e2b upload: %w", err)
	}
	return nil
}

func (c *e2bConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	data, err := c.client.Download(
		ctx, c.sandboxID, remote,
	)
	if err != nil {
		return fmt.Errorf("e2b download: %w", err)
	}
	if err := os.WriteFile(
		local, data, 0o644,
	); err != nil {
		return fmt.Errorf(
			"e2b download: write local: %w", err,
		)
	}
	return nil
}

// Forward is not supported via the E2B SDK.
func (c *e2bConnector) Forward(
	_ context.Context,
	_, _ int,
) (io.Closer, error) {
	return nil, fmt.Errorf(
		"e2b: port forwarding not supported via SDK",
	)
}

// CanForward reports false: Forward is unimplemented, so there is
// no local port to hand anyone.
func (c *e2bConnector) CanForward() bool { return false }

// SSHConfig returns nil; E2B is not SSH-capable.
func (c *e2bConnector) SSHConfig() *poddomain.SSHConfig {
	return nil
}

var _ poddomain.PortForwarder = (*e2bConnector)(nil)
