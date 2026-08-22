package sprites

import (
	"context"
	"fmt"
	"io"
	"os"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*spritesConnector)(nil)
	_ poddomain.PortForwarder = (*spritesConnector)(nil)
)

// spritesConnector implements Connector via the Sprites Go SDK.
// It is NOT SSH-capable; SSHConfig returns nil. Every call dials
// the sprite by name and wakes it if suspended.
type spritesConnector struct {
	name   string
	client SpritesClient
}

func (c *spritesConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	stdout, stderr, err := c.client.Exec(
		ctx, c.name, cmd,
	)
	if err != nil {
		return stdout, stderr, fmt.Errorf(
			"sprites exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *spritesConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	data, err := os.ReadFile(local)
	if err != nil {
		return fmt.Errorf(
			"sprites upload: read local: %w", err,
		)
	}
	if err := c.client.WriteFile(
		ctx, c.name, remote, data,
	); err != nil {
		return fmt.Errorf("sprites upload: %w", err)
	}
	return nil
}

func (c *spritesConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	data, err := c.client.ReadFile(
		ctx, c.name, remote,
	)
	if err != nil {
		return fmt.Errorf("sprites download: %w", err)
	}
	if err := os.WriteFile(
		local, data, 0o644,
	); err != nil {
		return fmt.Errorf(
			"sprites download: write local: %w", err,
		)
	}
	return nil
}

// Forward tunnels localhost:localPort to the sprite's
// remotePort over the SDK's raw TCP proxy. The local listener
// binds loopback only (sprites-go v0.1.0 listens on
// "localhost:<port>"), so nothing is exposed beyond this
// machine — the same guarantee `ssh -L` and the docker
// connector's bind=127.0.0.1 give.
func (c *spritesConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	closer, err := c.client.ProxyPort(
		ctx, c.name, localPort, remotePort,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"sprites forward: %w", err,
		)
	}
	return closer, nil
}

// CanForward reports true: Forward hands the caller a live
// loopback listener onto the sprite.
func (c *spritesConnector) CanForward() bool { return true }

// SSHConfig returns nil; Sprites is not SSH-capable.
func (c *spritesConnector) SSHConfig() *poddomain.SSHConfig {
	return nil
}
