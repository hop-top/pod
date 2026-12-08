package openshell

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*openshellConnector)(nil)
	_ poddomain.PortForwarder = (*openshellConnector)(nil)
)

// openshellConnector implements Connector and PortForwarder against
// the openshell CLI.
type openshellConnector struct {
	sandbox      string
	gwFlags      []string
	run          runner
	startForward forwardStarter
	ssh          *poddomain.SSHConfig
}

func (c *openshellConnector) withGateway(args ...string) []string {
	out := make([]string, 0, len(c.gwFlags)+len(args))
	out = append(out, c.gwFlags...)
	return append(out, args...)
}

// Exec runs cmd inside the sandbox via `openshell sandbox exec`.
func (c *openshellConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	args := c.withGateway(
		"sandbox", "exec",
		"-n", c.sandbox,
		"--no-tty", "--no-login-shell",
		"--", "sh", "-c", cmd,
	)
	stdout, stderr, err := c.run.Run(ctx, "openshell", args...)
	if err != nil {
		return stdout, stderr, fmt.Errorf("openshell exec: %w", err)
	}
	return stdout, stderr, nil
}

// Upload copies a local file or directory to the sandbox without
// applying .gitignore exclusions.
func (c *openshellConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	args := c.withGateway(
		"sandbox", "upload",
		c.sandbox, local, remote, "--no-git-ignore",
	)
	if _, stderr, err := c.run.Run(ctx, "openshell", args...); err != nil {
		return fmt.Errorf(
			"openshell upload: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}
	return nil
}

// Download copies a remote file or directory from the sandbox.
func (c *openshellConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	args := c.withGateway(
		"sandbox", "download",
		c.sandbox, remote, local,
	)
	if _, stderr, err := c.run.Run(ctx, "openshell", args...); err != nil {
		return fmt.Errorf(
			"openshell download: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}
	return nil
}

// processCloser stops the openshell forward subprocess on Close and
// reports its PID for computeruse.ForwardPID.
type processCloser struct {
	cmd *exec.Cmd
}

// ForwardPID returns the OS pid of the forward subprocess, or 0 if
// unavailable.
func (pc *processCloser) ForwardPID() int {
	if pc == nil || pc.cmd == nil || pc.cmd.Process == nil {
		return 0
	}
	return pc.cmd.Process.Pid
}

// Close terminates and reaps the forward subprocess.
func (pc *processCloser) Close() error {
	if pc == nil || pc.cmd == nil || pc.cmd.Process == nil {
		return nil
	}
	_ = pc.cmd.Process.Kill()
	return pc.cmd.Wait()
}

func startForwardProcess(
	ctx context.Context,
	name string,
	args ...string,
) (io.Closer, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("openshell forward: %w", err)
	}
	return &processCloser{cmd: cmd}, nil
}

// Forward binds a loopback-only local port to remotePort inside the
// sandbox using `openshell forward service`.
func (c *openshellConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	if localPort < 1 || localPort > 65535 {
		return nil, fmt.Errorf(
			"openshell forward: invalid local port %d", localPort,
		)
	}
	if remotePort < 1 || remotePort > 65535 {
		return nil, fmt.Errorf(
			"openshell forward: invalid remote port %d", remotePort,
		)
	}
	args := c.withGateway(
		"forward", "service", c.sandbox,
		"--target-port", strconv.Itoa(remotePort),
		"--local", fmt.Sprintf("127.0.0.1:%d", localPort),
	)
	start := c.startForward
	if start == nil {
		start = startForwardProcess
	}
	return start(ctx, "openshell", args...)
}

// CanForward reports true from a constant so typed-nil receivers
// remain safe.
func (c *openshellConnector) CanForward() bool { return true }

// SSHConfig returns a shallow copy of the pinned SSH configuration,
// or nil when SSH configuration could not be resolved.
func (c *openshellConnector) SSHConfig() *poddomain.SSHConfig {
	if c == nil || c.ssh == nil {
		return nil
	}
	cfg := *c.ssh
	return &cfg
}

// resolveSSHConfig queries `openshell sandbox ssh-config <sandbox>`,
// extracts Host/User/ProxyCommand (discarding OpenShell's lax
// StrictHostKeyChecking/UserKnownHostsFile lines), and applies
// per-sandbox TOFU host-key pinning via sshconn.Pin.
func resolveSSHConfig(
	ctx context.Context,
	r runner,
	sandbox string,
	gwFlags []string,
) (*poddomain.SSHConfig, error) {
	args := make([]string, 0, len(gwFlags)+3)
	args = append(args, gwFlags...)
	args = append(args, "sandbox", "ssh-config", sandbox)

	stdout, stderr, err := r.Run(ctx, "openshell", args...)
	if err != nil {
		return nil, fmt.Errorf(
			"openshell sandbox ssh-config: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}

	host, user, proxyCmd, port := parseSSHConfig(stdout)
	if host == "" || proxyCmd == "" {
		return nil, fmt.Errorf(
			"openshell sandbox ssh-config: missing Host or ProxyCommand",
		)
	}
	if user == "" {
		user = "sandbox"
	}
	if port <= 0 {
		port = 22
	}

	pinned, err := sshconn.Pin("openshell", sandbox, poddomain.SSHConfig{
		Host:         host,
		Port:         port,
		User:         user,
		ProxyCommand: proxyCmd,
	})
	if err != nil {
		return nil, err
	}
	return &pinned, nil
}

// parseSSHConfig extracts Host, User, Port, and ProxyCommand from
// OpenSSH config output, ignoring StrictHostKeyChecking and
// UserKnownHostsFile directives.
func parseSSHConfig(raw string) (host, user, proxyCmd string, port int) {
	port = 22
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val := splitSSHDirective(trimmed)
		if key == "" || val == "" {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			if host == "" {
				fields := strings.Fields(val)
				if len(fields) > 0 && fields[0] != "*" {
					host = fields[0]
				}
			}
		case "user":
			if user == "" {
				user = strings.TrimSpace(val)
			}
		case "port":
			if p, err := strconv.Atoi(strings.TrimSpace(val)); err == nil &&
				p > 0 && p <= 65535 {
				port = p
			}
		case "proxycommand":
			if proxyCmd == "" {
				proxyCmd = strings.TrimSpace(val)
			}
		}
	}
	return host, user, proxyCmd, port
}

func splitSSHDirective(line string) (string, string) {
	idx := strings.IndexAny(line, " \t=")
	if idx <= 0 {
		return "", ""
	}
	key := line[:idx]
	rest := strings.TrimLeft(line[idx:], " \t=")
	return key, strings.TrimSpace(rest)
}
