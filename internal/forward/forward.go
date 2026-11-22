package forward

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// SSHForwarder implements Service using SSH tunnels via
// the Runner interface.
type SSHForwarder struct {
	Runner ssh.Runner
}

// NewSSHForwarder creates a forward service backed by the
// given command runner.
func NewSSHForwarder(r ssh.Runner) *SSHForwarder {
	return &SSHForwarder{Runner: r}
}

// Forward opens SSH tunnels for each mapping and blocks
// until ctx is cancelled.
func (f *SSHForwarder) Forward(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	mappings []PortMapping,
) error {
	if len(mappings) == 0 {
		return fmt.Errorf("no port mappings provided")
	}

	args := forwardArgs(conn, mappings)
	return f.Runner.Interactive(ctx, "ssh", args...)
}

// AutoDetect scans the remote for known listening services.
func (f *SSHForwarder) AutoDetect(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
) ([]DetectedPort, error) {
	args := sshExecArgs(conn, "ss", "-tlnp")
	out, err := f.Runner.Run(ctx, "ssh", args...)
	if err != nil {
		return nil, fmt.Errorf(
			"remote ss scan: %w", err,
		)
	}
	return parseListeners(out), nil
}

// forwardArgs builds SSH args with loopback-bound -L flags for each
// mapping plus ExitOnForwardFailure and -N (no remote command).
func forwardArgs(
	conn *domain.SSHConfig,
	mappings []PortMapping,
) []string {
	args := sshBaseArgs(conn)
	args = append(args, "-o", "ExitOnForwardFailure=yes")
	for _, m := range mappings {
		args = append(args, "-L", fmt.Sprintf(
			"127.0.0.1:%d:localhost:%d", m.Local, m.Remote,
		))
	}
	args = append(args, "-N",
		conn.Target(),
	)
	return args
}

// sshBaseArgs builds common SSH flags.
func sshBaseArgs(conn *domain.SSHConfig) []string {
	var args []string
	if conn.KeyPath != "" {
		args = append(args, "-i", conn.KeyPath)
	}
	if conn.Port != 0 && conn.Port != 22 {
		args = append(args,
			"-p", fmt.Sprintf("%d", conn.Port),
		)
	}
	args = append(args, conn.HostKeyArgs()...)
	args = append(args, "-o", "LogLevel=ERROR")
	return append(args, conn.ProxyArgs()...)
}

// sshExecArgs builds args for running a remote command.
func sshExecArgs(
	conn *domain.SSHConfig, cmd ...string,
) []string {
	args := sshBaseArgs(conn)
	args = append(args,
		conn.Target(),
	)
	args = append(args, cmd...)
	return args
}

// FormatMappings returns a human-readable port table.
func FormatMappings(mappings []PortMapping) string {
	parts := make([]string, len(mappings))
	for i, m := range mappings {
		parts[i] = fmt.Sprintf(
			"%d->%d", m.Local, m.Remote,
		)
	}
	return strings.Join(parts, ", ")
}
