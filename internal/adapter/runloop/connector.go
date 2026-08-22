package runloop

import (
	"context"
	"fmt"
	"io"
	"os"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*runloopConnector)(nil)
	_ poddomain.PortForwarder = (*runloopConnector)(nil)
)

// runloopConnector implements Connector over the Runloop HTTP
// API. Exec and file transfer ride execute_sync and
// upload_file/download_file; SSH credentials, when materialized,
// ride the devbox's per-devbox key pair.
type runloopConnector struct {
	devboxID string
	client   RunloopClient

	// ssh is the materialized SSH config, nil when
	// materialization was skipped or failed. Exec and file
	// transfer never depend on it.
	ssh *poddomain.SSHConfig
}

func (c *runloopConnector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	res, err := c.client.ExecuteSync(
		ctx, c.devboxID, cmd,
	)
	if err != nil {
		return "", "", fmt.Errorf(
			"runloop exec: %w", err,
		)
	}
	if res.ExitStatus != 0 {
		return res.Stdout, res.Stderr, fmt.Errorf(
			"runloop exec: command exited %d",
			res.ExitStatus,
		)
	}
	return res.Stdout, res.Stderr, nil
}

func (c *runloopConnector) Upload(
	ctx context.Context, local, remote string,
) error {
	data, err := os.ReadFile(local)
	if err != nil {
		return fmt.Errorf(
			"runloop upload: read local: %w", err,
		)
	}
	if err := c.client.UploadFile(
		ctx, c.devboxID, remote, data,
	); err != nil {
		return fmt.Errorf("runloop upload: %w", err)
	}
	return nil
}

func (c *runloopConnector) Download(
	ctx context.Context, remote, local string,
) error {
	data, err := c.client.DownloadFile(
		ctx, c.devboxID, remote,
	)
	if err != nil {
		return fmt.Errorf("runloop download: %w", err)
	}
	if err := os.WriteFile(
		local, data, 0o644,
	); err != nil {
		return fmt.Errorf(
			"runloop download: write local: %w", err,
		)
	}
	return nil
}

// Forward is refused. Runloop's SSH rides a TLS ProxyCommand to
// their gateway; whether `ssh -L` (a local forward) carries
// traffic through that proxy is an inference from "the far end is
// a standard sshd", not a documented capability — Runloop's own
// tunnels product exposes public URLs only. Until a live probe
// measures `ssh -L` through the ProxyCommand, claiming a forward
// here would hand callers a local port nothing serves.
func (c *runloopConnector) Forward(
	_ context.Context, _, _ int,
) (io.Closer, error) {
	return nil, fmt.Errorf(
		"runloop: port forwarding not supported: " +
			"ssh -L through Runloop's TLS ProxyCommand " +
			"is undocumented and unprobed",
	)
}

// CanForward reports false, deliberately and from a constant.
//
// UNPROBED ASSUMPTION, by name: "Runloop's SSH endpoint is a
// standard sshd, therefore ssh -L local forwarding works through
// their TLS ProxyCommand". Nothing in Runloop's docs promises
// this, and it has not been measured against a live devbox. Flip
// this to true only after a live `ssh -L` probe through the
// ProxyCommand (see SSHProxyCommand) demonstrably carries
// traffic — and implement Forward on that evidence.
func (c *runloopConnector) CanForward() bool { return false }

// SSHConfig returns the materialized SSH details, or nil when the
// key pair could not be fetched. Note the domain struct cannot
// carry the required ProxyCommand; see SSHProxyCommand and the
// per-devbox config snippet written next to the key.
func (c *runloopConnector) SSHConfig() *poddomain.SSHConfig {
	if c.ssh == nil {
		return nil
	}
	cfg := *c.ssh
	return &cfg
}
