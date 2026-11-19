// Package exedev adapts pod to exe.dev: HTTPS control plane,
// direct-SSH data plane.
package exedev

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*sshConnector)(nil)
	_ poddomain.PortForwarder = (*sshConnector)(nil)
)

// connRunner abstracts command execution for testability.
type connRunner interface {
	Run(
		ctx context.Context,
		name string,
		args ...string,
	) (stdout, stderr string, err error)
}

// connExecRunner is the default runner backed by os/exec.
type connExecRunner struct{}

func (connExecRunner) Run(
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

// sshConnector implements poddomain.Connector over direct SSH to
// the VM: exedev@<name>.exe.xyz:22, auth resolved by the
// account's SSH keys / agent (empty KeyPath is the normal case —
// probed 2026-08-24, default key auth works with zero config).
//
// Direct means direct: never the `ssh exe.dev ssh <vm>` relay
// (extra hop; exe.dev itself recommends against it) and never the
// https_url proxy (account-scoped and internet-reachable when
// shared — the property that disqualified E2B's hosted view under
// no-public-ports).
type sshConnector struct {
	cfg poddomain.SSHConfig
	run connRunner

	// startForward launches the ssh process carrying a Forward;
	// tests inject a fake to keep ssh(1) out of the suite.
	startForward func(
		ctx context.Context, args []string,
	) (io.Closer, error)
}

// newSSHConnector builds the exe.dev data-plane connector from
// the VM's SSH coordinates. cfg carries the host-key pin
// (connectorFor sets it); every ssh, scp and forward below
// verifies it.
func newSSHConnector(
	cfg poddomain.SSHConfig,
) poddomain.Connector {
	return &sshConnector{
		cfg:          cfg,
		run:          connExecRunner{},
		startForward: forwardStartSSH,
	}
}

// connBaseArgs returns common ssh flags, host-key pin first.
// Host keys are per-VM on exe.dev and the control plane exposes
// none, so the pin is trust-on-first-use (accept-new) in the VM's
// own known_hosts file; a changed key is refused.
func (c *sshConnector) connBaseArgs() []string {
	args := append(c.cfg.HostKeyArgs(),
		"-p", fmt.Sprintf("%d", c.cfg.Port),
	)
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	return args
}

// scpBaseArgs is connBaseArgs with scp's -P port flag.
func (c *sshConnector) scpBaseArgs() []string {
	args := append(c.cfg.HostKeyArgs(),
		"-P", fmt.Sprintf("%d", c.cfg.Port),
	)
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	return args
}

// connTarget returns user@host.
func (c *sshConnector) connTarget() string {
	return fmt.Sprintf("%s@%s", c.cfg.User, c.cfg.Host)
}

func (c *sshConnector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	args := c.connBaseArgs()
	args = append(args, c.connTarget(), cmd)
	stdout, stderr, err := c.run.Run(ctx, "ssh", args...)
	return stdout, stderr, sshconn.WrapHostKeyError(
		c.cfg, stderr, err,
	)
}

func (c *sshConnector) Upload(
	ctx context.Context, local, remote string,
) error {
	args := c.scpBaseArgs()
	dst := fmt.Sprintf("%s:%s", c.connTarget(), remote)
	args = append(args, local, dst)

	_, stderr, err := c.run.Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf(
			"scp upload: %s: %w", stderr,
			sshconn.WrapHostKeyError(c.cfg, stderr, err),
		)
	}
	return nil
}

func (c *sshConnector) Download(
	ctx context.Context, remote, local string,
) error {
	args := c.scpBaseArgs()
	src := fmt.Sprintf("%s:%s", c.connTarget(), remote)
	args = append(args, src, local)

	_, stderr, err := c.run.Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf(
			"scp download: %s: %w", stderr,
			sshconn.WrapHostKeyError(c.cfg, stderr, err),
		)
	}
	return nil
}

// forwardArgs builds the ssh invocation carrying a Forward: a
// plain `ssh -L` on the direct channel.
//
// The explicit 127.0.0.1 bind on the local end is load-bearing,
// same lesson as the docker adapter's socat listener: a forward
// that accepts on every interface puts the pod's port on the LAN.
// `ssh -L` defaults to loopback, but the default is one
// GatewayPorts setting away from changing under us — say it.
func forwardArgs(
	cfg poddomain.SSHConfig, localPort, remotePort int,
) []string {
	args := append(cfg.HostKeyArgs(),
		"-p", fmt.Sprintf("%d", cfg.Port),
	)
	if cfg.KeyPath != "" {
		args = append(args, "-i", cfg.KeyPath)
	}
	return append(args,
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=20",
		"-L", fmt.Sprintf(
			"127.0.0.1:%d:127.0.0.1:%d",
			localPort, remotePort,
		),
		"-N", fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
	)
}

// forwardProcCloser kills the ssh process carrying a forward on
// Close, and exposes its pid so a later `pod` invocation can stop
// a tunnel this process did not open (computeruse.TunnelPIDer).
type forwardProcCloser struct {
	cmd *exec.Cmd
}

func (pc *forwardProcCloser) ForwardPID() int {
	if pc.cmd == nil || pc.cmd.Process == nil {
		return 0
	}
	return pc.cmd.Process.Pid
}

func (pc *forwardProcCloser) Close() error {
	if pc.cmd.Process != nil {
		_ = pc.cmd.Process.Kill()
		return pc.cmd.Wait()
	}
	return nil
}

// forwardStartSSH is the production startForward.
func forwardStartSSH(
	ctx context.Context, args []string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf(
			"exedev forward (ssh): %w", err,
		)
	}
	return &forwardProcCloser{cmd: cmd}, nil
}

// Forward opens `ssh -L` over the direct SSH channel to the VM.
func (c *sshConnector) Forward(
	ctx context.Context, localPort, remotePort int,
) (io.Closer, error) {
	start := c.startForward
	if start == nil {
		start = forwardStartSSH
	}
	return start(ctx, forwardArgs(
		c.cfg, localPort, remotePort,
	))
}

// CanForward reports true, from a constant (nil receivers reach
// this method).
//
// MEASURED 2026-08-24 against a live VM: `ssh -L` on the direct
// channel carried HTTP traffic from a VM-side server to a local
// loopback port (HTTP 200 through the tunnel). The display stack
// is not preinstalled in exeuntu; the connector guarantees the
// forward, not the packages.
func (c *sshConnector) CanForward() bool { return true }

func (c *sshConnector) SSHConfig() *poddomain.SSHConfig {
	cfg := c.cfg
	return &cfg
}
