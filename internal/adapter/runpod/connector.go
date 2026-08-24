package runpod

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*runpodConnector)(nil)
	_ poddomain.PortForwarder = (*runpodConnector)(nil)
)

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

// runpodConnector implements poddomain.Connector over SSH.
// Runpod's v2 API exposes no exec, file-transfer, or tunnel
// endpoint — everything rides ssh(1)/scp(1) against the
// endpoints the API reports in the pod's ssh block:
//
//   - direct: the pod's own sshd via its published 22/tcp
//     mapping; full SSH feature set (docs). Exec, Upload,
//     Download and Forward all require it.
//   - proxy: Runpod's SSH gateway. The spec documents it as
//     carrying an interactive shell ONLY — no SCP, SFTP, rsync
//     or port forwarding — so it backs SSHConfig (interactive
//     `pod ssh`) as a fallback and nothing else. Whether a
//     one-shot `ssh host cmd` survives the proxy is unmeasured;
//     routing Exec through it could hang a session instead of
//     failing, so Exec refuses rather than gambles.
type runpodConnector struct {
	podID string

	// direct and proxy mirror the pod's ssh block; either may
	// be nil (stopped pod, no machine assignment, or no 22/tcp
	// public mapping).
	direct *SSHEndpoint
	proxy  *SSHEndpoint

	// keyPath is the private key whose .pub was injected at
	// create time; empty means "let ssh pick its default
	// identities" (account-registered keys).
	keyPath string

	// run executes ssh/scp; tests inject a fake.
	run runner

	// startForward launches the ssh process carrying a Forward;
	// tests inject a fake to keep ssh(1) out of the suite.
	startForward func(
		ctx context.Context, args []string,
	) (io.Closer, error)
}

// errNoDirectSSH names the one condition behind every refused
// verb here, with the fix spelled out.
func (c *runpodConnector) errNoDirectSSH(
	verb string,
) error {
	return fmt.Errorf(
		"runpod %s: pod %s has no direct SSH endpoint — "+
			"Runpod's SSH proxy carries an interactive shell "+
			"only (no exec, SCP/SFTP, or port forwarding). "+
			"The direct endpoint needs \"22/tcp\" in the "+
			"pod's ports (the adapter always requests it), a "+
			"running pod, and a machine with a public IP; "+
			"stopped pods have none",
		verb, c.podID,
	)
}

// sshArgs builds the common ssh flags for the direct endpoint.
// Host keys are per-pod ephemera on Runpod — a fresh pod means a
// fresh sshd key — so strict checking is off, same trade the
// runloop adapter documents.
func (c *runpodConnector) sshArgs() []string {
	args := []string{
		"-p", strconv.Itoa(c.direct.Port),
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
	}
	if c.keyPath != "" {
		args = append(args, "-i", c.keyPath)
	}
	return args
}

func (c *runpodConnector) target() string {
	return c.direct.Username + "@" + c.direct.Host
}

func (c *runpodConnector) runner() runner {
	if c.run != nil {
		return c.run
	}
	return execRunner{}
}

func (c *runpodConnector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	if c.direct == nil {
		return "", "", c.errNoDirectSSH("exec")
	}
	args := append(c.sshArgs(), c.target(), cmd)
	return c.runner().Run(ctx, "ssh", args...)
}

// scpArgs builds the common scp flags (scp spells the port flag
// -P where ssh spells it -p).
func (c *runpodConnector) scpArgs() []string {
	args := []string{
		"-P", strconv.Itoa(c.direct.Port),
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
	}
	if c.keyPath != "" {
		args = append(args, "-i", c.keyPath)
	}
	return args
}

func (c *runpodConnector) Upload(
	ctx context.Context, local, remote string,
) error {
	if c.direct == nil {
		return c.errNoDirectSSH("upload")
	}
	args := append(
		c.scpArgs(), local, c.target()+":"+remote,
	)
	_, stderr, err := c.runner().Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf(
			"runpod upload: %s: %w", stderr, err,
		)
	}
	return nil
}

func (c *runpodConnector) Download(
	ctx context.Context, remote, local string,
) error {
	if c.direct == nil {
		return c.errNoDirectSSH("download")
	}
	args := append(
		c.scpArgs(), c.target()+":"+remote, local,
	)
	_, stderr, err := c.runner().Run(ctx, "scp", args...)
	if err != nil {
		return fmt.Errorf(
			"runpod download: %s: %w", stderr, err,
		)
	}
	return nil
}

// forwardArgs builds the ssh invocation carrying a Forward. The
// explicit 127.0.0.1 bind on the local end is load-bearing (the
// docker adapter's socat lesson): `ssh -L` defaults to loopback,
// but the default is one GatewayPorts setting away from putting
// the pod's port on the LAN — say it.
func (c *runpodConnector) forwardArgs(
	localPort, remotePort int,
) []string {
	args := c.sshArgs()
	return append(args,
		"-o", "ExitOnForwardFailure=yes",
		"-L", fmt.Sprintf(
			"127.0.0.1:%d:127.0.0.1:%d",
			localPort, remotePort,
		),
		"-N", c.target(),
	)
}

// processCloser kills the ssh process carrying a forward on
// Close.
type processCloser struct {
	cmd *exec.Cmd
}

func (pc *processCloser) Close() error {
	if pc.cmd.Process != nil {
		_ = pc.cmd.Process.Kill()
		return pc.cmd.Wait()
	}
	return nil
}

// startSSHForward is the production startForward.
func startSSHForward(
	ctx context.Context, args []string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf(
			"runpod forward (ssh): %w", err,
		)
	}
	return &processCloser{cmd: cmd}, nil
}

// Forward opens `ssh -L` against the direct endpoint. See
// CanForward for why this transport does not yet advertise
// itself to tunnelling callers.
func (c *runpodConnector) Forward(
	ctx context.Context, localPort, remotePort int,
) (io.Closer, error) {
	if c.direct == nil {
		return nil, c.errNoDirectSSH("forward")
	}
	start := c.startForward
	if start == nil {
		start = startSSHForward
	}
	return start(
		ctx, c.forwardArgs(localPort, remotePort),
	)
}

// CanForward reports false, from a constant (nil receivers reach
// this method).
//
// UNMEASURED as of 2026-08-22: `ssh -L` through a live pod's
// direct endpoint has never been carried end to end by this
// adapter — no credentials were available when it was built. The
// docs say the direct endpoint is a plain sshd with the full SSH
// feature set, which is exactly the standard-sshd assumption the
// runloop adapter once shipped unprobed and later had to
// measure. Forward is implemented and testable; flip this to
// true only after a live `ssh -L` demonstrably carries traffic
// (the integration probe test does it on demand).
func (c *runpodConnector) CanForward() bool { return false }

// SSHConfig returns connection details for `pod ssh`: the direct
// endpoint when the pod has one (full SSH), otherwise the proxy
// endpoint (interactive shell — the documented basic method),
// otherwise nil.
//
// The domain struct carries host/port/user/key only; both
// variants fit it. For the proxy, Username is the routing token
// the API mints (podID-fragment), not a user account on the pod.
func (c *runpodConnector) SSHConfig() *poddomain.SSHConfig {
	ep := c.direct
	if ep == nil {
		ep = c.proxy
	}
	if ep == nil {
		return nil
	}
	return &poddomain.SSHConfig{
		Host:    ep.Host,
		Port:    ep.Port,
		User:    ep.Username,
		KeyPath: c.keyPath,
	}
}
