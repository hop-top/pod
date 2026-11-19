package runloop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*runloopConnector)(nil)
	_ poddomain.PortForwarder = (*runloopConnector)(nil)
)

// execWaitSliceSeconds is the per-call executions wait budget;
// the API caps one long-poll at 25 seconds.
const execWaitSliceSeconds = 25

// defaultSSHReadyTimeout bounds the pre-tunnel readiness wait.
// Measured 2026-08-22: the SSH gateway registers a devbox 1-7s
// AFTER the devbox reports running — early connections TLS-accept
// and then close ("Connection closed by UNKNOWN"), which kills an
// ExitOnForwardFailure tunnel instantly. Forward therefore
// confirms one ssh handshake before opening the tunnel.
const defaultSSHReadyTimeout = 60 * time.Second

// runloopConnector implements Connector over the Runloop HTTP
// API. Exec rides execute_async + executions polling (the live
// service deprecates execute_sync); files ride
// upload_file/download_file; Forward rides `ssh -L` through the
// TLS ProxyCommand written at materialization time.
type runloopConnector struct {
	devboxID string
	client   RunloopClient

	// ssh is the materialized SSH config and sshConf the path of
	// its ssh_config snippet; both empty when materialization was
	// skipped or failed. Exec and file transfer never depend on
	// them; Forward does.
	ssh     *poddomain.SSHConfig
	sshConf string

	// execTimeout bounds one Exec end to end. Load-bearing:
	// a command that leaves background children (daemon starts)
	// keeps its execution "running" forever — measured live — so
	// an unbounded poll would never return.
	execTimeout time.Duration

	// startForward launches the ssh process carrying a Forward;
	// tests inject a fake to keep ssh(1) out of the suite.
	startForward func(
		ctx context.Context, args []string,
	) (io.Closer, error)

	// checkSSH performs one ssh handshake probe for the
	// readiness wait; tests inject a fake.
	checkSSH func(
		ctx context.Context, confPath, host string,
	) error

	// sshReadyTimeout bounds the readiness wait; zero means the
	// default. Tests shrink it.
	sshReadyTimeout time.Duration
}

func (c *runloopConnector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	start, err := c.client.ExecuteAsync(
		ctx, c.devboxID, cmd,
	)
	if err != nil {
		return "", "", fmt.Errorf(
			"runloop exec: %w", err,
		)
	}

	deadline := time.Now().Add(c.execTimeout)
	for {
		res, err := c.client.WaitForExecution(
			ctx, c.devboxID, start.ExecutionID,
			[]string{ExecCompleted},
			execWaitSliceSeconds,
		)
		switch {
		case errors.Is(err, ErrWaitTimeout):
			if time.Now().After(deadline) {
				return "", "", fmt.Errorf(
					"runloop exec: not completed after "+
						"%s; commands that leave background "+
						"processes never complete — detach "+
						"daemons via ExecuteAsync instead",
					c.execTimeout,
				)
			}
			continue
		case err != nil:
			return "", "", fmt.Errorf(
				"runloop exec: wait: %w", err,
			)
		}

		if res.Status != ExecCompleted {
			return "", "", fmt.Errorf(
				"runloop exec: wait returned status %q",
				res.Status,
			)
		}
		if res.ExitStatus == nil {
			return res.Stdout, res.Stderr, fmt.Errorf(
				"runloop exec: completed without exit " +
					"status",
			)
		}
		if *res.ExitStatus != 0 {
			return res.Stdout, res.Stderr, fmt.Errorf(
				"runloop exec: command exited %d",
				*res.ExitStatus,
			)
		}
		return res.Stdout, res.Stderr, nil
	}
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

// forwardArgs builds the ssh invocation carrying a Forward.
//
// The explicit 127.0.0.1 bind on the local end is load-bearing,
// same lesson as the docker adapter's socat listener: a forward
// that accepts on every interface puts the pod's port on the LAN.
// `ssh -L` defaults to loopback, but the default is one
// GatewayPorts setting away from changing under us — say it.
func forwardArgs(
	confPath, host string, localPort, remotePort int,
) []string {
	return []string{
		"-F", confPath,
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ConnectTimeout=20",
		"-L", fmt.Sprintf(
			"127.0.0.1:%d:127.0.0.1:%d",
			localPort, remotePort,
		),
		"-N", host,
	}
}

// processCloser kills the ssh process carrying a forward on
// Close, and exposes its pid so a later `pod` invocation can stop
// a tunnel this process did not open (computeruse.TunnelPIDer).
type processCloser struct {
	cmd *exec.Cmd
}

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

// startSSHForward is the production startForward.
func startSSHForward(
	ctx context.Context, args []string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf(
			"runloop forward (ssh): %w", err,
		)
	}
	return &processCloser{cmd: cmd}, nil
}

// checkSSHOnce is the production checkSSH: one BatchMode
// handshake through the ProxyCommand, stderr preserved as
// evidence.
func checkSSHOnce(
	ctx context.Context, confPath, host string,
) error {
	cmd := exec.CommandContext(ctx, "ssh",
		"-F", confPath,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		host, "true",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf(
			"%w: %s", err,
			bytes.TrimSpace(stderr.Bytes()),
		)
	}
	return nil
}

// waitSSHReady blocks until one ssh handshake succeeds, the
// readiness timeout elapses, or ctx is done. See
// defaultSSHReadyTimeout for why this exists at all.
func (c *runloopConnector) waitSSHReady(
	ctx context.Context,
) error {
	check := c.checkSSH
	if check == nil {
		check = checkSSHOnce
	}
	timeout := c.sshReadyTimeout
	if timeout == 0 {
		timeout = defaultSSHReadyTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		err := check(ctx, c.sshConf, c.ssh.Host)
		if err == nil {
			return nil
		}
		// ssh's refusal text rides in err (checkSSHOnce keeps
		// stderr). A changed key never heals by waiting.
		var hk *sshconn.HostKeyError
		if herr := sshconn.WrapHostKeyError(
			*c.ssh, "", err,
		); errors.As(herr, &hk) {
			return fmt.Errorf("runloop forward: %w", herr)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if time.Now().After(deadline) {
			return fmt.Errorf(
				"runloop forward: ssh not ready after "+
					"%s: %w", timeout, err,
			)
		}
		time.Sleep(3 * time.Second)
	}
}

// Forward opens `ssh -L` through Runloop's TLS ProxyCommand,
// using the ssh_config snippet written at materialization time.
// It needs the materialized credentials; without them there is no
// key and no proxy to ride. One handshake is confirmed first —
// the gateway registers fresh devboxes seconds after they report
// running, and an unconfirmed tunnel dies on that gap.
func (c *runloopConnector) Forward(
	ctx context.Context, localPort, remotePort int,
) (io.Closer, error) {
	if c.ssh == nil || c.sshConf == "" {
		return nil, fmt.Errorf(
			"runloop forward: SSH credentials not " +
				"materialized; cannot open tunnel",
		)
	}
	if err := c.waitSSHReady(ctx); err != nil {
		return nil, err
	}
	start := c.startForward
	if start == nil {
		start = startSSHForward
	}
	return start(ctx, forwardArgs(
		c.sshConf, c.ssh.Host, localPort, remotePort,
	))
}

// CanForward reports true, from a constant (nil receivers reach
// this method).
//
// MEASURED 2026-08-22 against a live devbox: `ssh -L` through the
// TLS ProxyCommand (openssl s_client to ssh.runloop.ai:443, SNI
// naming the devbox host) carried HTTP traffic from a devbox-side
// server to a local loopback port, repeatedly. This replaces the
// earlier unprobed standard-sshd assumption; the integration
// probe test re-measures it on demand.
func (c *runloopConnector) CanForward() bool { return true }

// SSHConfig returns the materialized SSH details, or nil when the
// key pair could not be fetched. The config carries the TLS
// ProxyCommand (see SSHProxyCommand); the per-devbox snippet
// written next to the key is the standalone equivalent.
func (c *runloopConnector) SSHConfig() *poddomain.SSHConfig {
	if c.ssh == nil {
		return nil
	}
	cfg := *c.ssh
	return &cfg
}
