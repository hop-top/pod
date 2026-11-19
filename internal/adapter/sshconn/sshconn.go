// Package sshconn is the shared SSH Connector for cloud-VM
// adapters (aws, digitalocean, hetzner, gcloud): the provider CLI
// resolves the address, this package carries Exec, file transfer
// and forwards over plain ssh/scp.
package sshconn

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// Runner abstracts command execution for testability. It matches
// the runner each provider adapter already carries.
type Runner interface {
	Run(
		ctx context.Context, name string, args ...string,
	) (stdout, stderr string, err error)
}

// ExecRunner shells out via os/exec.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(
	ctx context.Context, name string, args ...string,
) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return out.String(), errBuf.String(), err
}

// Connector implements poddomain.Connector over ssh.
type Connector struct {
	cfg poddomain.SSHConfig
	run Runner
}

var (
	_ poddomain.Connector     = (*Connector)(nil)
	_ poddomain.PortForwarder = (*Connector)(nil)
)

// New returns a Connector for cfg. A nil runner shells out.
func New(cfg poddomain.SSHConfig, r Runner) *Connector {
	if r == nil {
		r = ExecRunner{}
	}
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	return &Connector{cfg: cfg, run: r}
}

// opts are the non-interactive options every call carries. VM
// addresses are recycled across pods, so host keys are not pinned.
func (c *Connector) opts(portFlag string) []string {
	args := []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
		"-o", "BatchMode=yes",
		portFlag, fmt.Sprintf("%d", c.cfg.Port),
	}
	if c.cfg.KeyPath != "" {
		args = append(args, "-i", c.cfg.KeyPath)
	}
	return append(args, c.cfg.ProxyArgs()...)
}

// Exec runs cmd on the VM.
func (c *Connector) Exec(
	ctx context.Context, cmd string,
) (string, string, error) {
	args := append(c.opts("-p"), c.cfg.Target(), cmd)
	return c.run.Run(ctx, "ssh", args...)
}

// Upload copies local to remote via scp.
func (c *Connector) Upload(
	ctx context.Context, local, remote string,
) error {
	args := append(c.opts("-P"), local, c.cfg.Target()+":"+remote)
	if _, stderr, err := c.run.Run(ctx, "scp", args...); err != nil {
		return fmt.Errorf("scp upload: %s: %w", strings.TrimSpace(stderr), err)
	}
	return nil
}

// Download copies remote to local via scp.
func (c *Connector) Download(
	ctx context.Context, remote, local string,
) error {
	args := append(c.opts("-P"), c.cfg.Target()+":"+remote, local)
	if _, stderr, err := c.run.Run(ctx, "scp", args...); err != nil {
		return fmt.Errorf("scp download: %s: %w", strings.TrimSpace(stderr), err)
	}
	return nil
}

type cancelCloser struct{ cancel context.CancelFunc }

func (f *cancelCloser) Close() error { f.cancel(); return nil }

// Forward opens `ssh -L` to the VM until the closer is closed.
func (c *Connector) Forward(
	ctx context.Context, localPort, remotePort int,
) (io.Closer, error) {
	args := append(c.opts("-p"),
		"-o", "ExitOnForwardFailure=yes",
		"-L", fmt.Sprintf("%d:localhost:%d", localPort, remotePort),
		"-N", c.cfg.Target())
	fwdCtx, cancel := context.WithCancel(ctx)
	go func() { _, _, _ = c.run.Run(fwdCtx, "ssh", args...) }()
	return &cancelCloser{cancel: cancel}, nil
}

// CanForward reports true: Forward is an `ssh -L` local forward.
func (c *Connector) CanForward() bool { return true }

// SSHConfig returns a copy of the connection details.
func (c *Connector) SSHConfig() *poddomain.SSHConfig {
	cfg := c.cfg
	return &cfg
}

// Address cleans a provider CLI address answer: first
// whitespace-separated field that is not an empty marker
// ("None", "null", "-"). Empty string when none.
func Address(out string) string {
	for _, f := range strings.Fields(out) {
		switch strings.ToLower(f) {
		case "none", "null", "-", "<none>":
			continue
		}
		return f
	}
	return ""
}

// ValidID rejects ids ssh/provider CLIs could parse as flags.
func ValidID(id string) error {
	if id == "" || strings.HasPrefix(id, "-") ||
		strings.ContainsAny(id, " \t\n") {
		return fmt.Errorf("invalid instance id %q", id)
	}
	return nil
}

// Str reads a string override.
func Str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}
