// Package sshconn is the shared SSH Connector for cloud-VM
// adapters (aws, digitalocean, hetzner, gcloud): the provider CLI
// resolves the address, this package carries Exec, file transfer
// and forwards over plain ssh/scp.
package sshconn

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"hop.top/kit/go/core/xdg"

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

// New returns a Connector for the VM `id` of `provider`. The
// host key is pinned per instance: first contact records it in a
// 0600 known_hosts file under pod's state dir (keyed by provider
// and id, via HostKeyAlias, so address changes neither evade nor
// inherit a pin), and a later change for the same instance is
// refused. No provider CLI exposes the key without a real call,
// so trust-on-first-use (accept-new) is the floor. A nil runner
// shells out.
func New(
	provider, id string, cfg poddomain.SSHConfig, r Runner,
) (*Connector, error) {
	cfg, err := Pin(provider, id, cfg)
	if err != nil {
		return nil, err
	}
	if r == nil {
		r = ExecRunner{}
	}
	if cfg.Port == 0 {
		cfg.Port = 22
	}
	return &Connector{cfg: cfg, run: r}, nil
}

// Pin returns cfg with per-instance host-key pinning applied:
// the instance's 0600 known_hosts file (created on demand),
// accept-new, and HostKeyAlias=<provider>-<id>. Adapters that own
// their transport (runpod, runloop, exedev) call it so every
// ssh/scp/rsync/forward builder consuming SSHConfig.HostKeyArgs
// verifies the same pin.
func Pin(
	provider, id string, cfg poddomain.SSHConfig,
) (poddomain.SSHConfig, error) {
	path, err := pin(provider, id)
	if err != nil {
		return cfg, err
	}
	cfg.KnownHostsFile = path
	cfg.HostKeyPolicy = "accept-new"
	cfg.HostKeyAlias = provider + "-" + id
	return cfg, nil
}

// HostKeyError reports that ssh refused a pinned host key. The
// message names the pin file so a recreate-without-destroy is
// fixable without reading ssh's wall of warnings.
type HostKeyError struct {
	File string
	Err  error
}

func (e *HostKeyError) Error() string {
	return fmt.Sprintf(
		"host key changed for a pinned instance (possible "+
			"impersonation); if this instance was recreated "+
			"under the same id without a successful destroy, "+
			"delete %s and retry: %v", e.File, e.Err,
	)
}

func (e *HostKeyError) Unwrap() error { return e.Err }

// WrapHostKeyError turns ssh's host-key refusal (found in
// stderr or in err's text) into a *HostKeyError naming
// cfg.KnownHostsFile. Any other error, a nil error and an
// unpinned cfg pass through unchanged.
func WrapHostKeyError(
	cfg poddomain.SSHConfig, stderr string, err error,
) error {
	if err == nil || cfg.KnownHostsFile == "" {
		return err
	}
	for _, s := range []string{stderr, err.Error()} {
		if strings.Contains(s, "REMOTE HOST IDENTIFICATION HAS CHANGED") ||
			strings.Contains(s, "Host key verification failed") {
			return &HostKeyError{File: cfg.KnownHostsFile, Err: err}
		}
	}
	return err
}

// knownHostsPath is <state>/ssh/known_hosts/<provider>-<id>.
func knownHostsPath(provider, id string) (string, error) {
	if err := ValidID(provider); err != nil {
		return "", err
	}
	if err := ValidID(id); err != nil {
		return "", err
	}
	st, err := xdg.StateDir("pod")
	if err != nil {
		return "", fmt.Errorf("state dir: %w", err)
	}
	return filepath.Join(st, "ssh", "known_hosts", provider+"-"+id), nil
}

// pin creates the instance's known_hosts file (0600) in its
// directory (0700) and returns the path.
func pin(provider, id string) (string, error) {
	path, err := knownHostsPath(provider, id)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("known_hosts dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("known_hosts file: %w", err)
	}
	_ = f.Close()
	return path, os.Chmod(path, 0o600)
}

// ForgetHostKeys deletes the instance's pinned host keys (and
// ssh's .old backup). Adapters call it when the VM is destroyed so
// a recycled id starts with a clean pin. Absent files are not an
// error.
func ForgetHostKeys(provider, id string) error {
	path, err := knownHostsPath(provider, id)
	if err != nil {
		return err
	}
	for _, p := range []string{path, path + ".old"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// opts are the non-interactive options every call carries,
// including the pinned host-key verification.
func (c *Connector) opts(portFlag string) []string {
	args := append(c.cfg.HostKeyArgs(),
		"-o", "LogLevel=ERROR",
		"-o", "BatchMode=yes",
		portFlag, fmt.Sprintf("%d", c.cfg.Port),
	)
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

var validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)

// ValidID rejects ids that provider CLIs could parse as flags or
// that could escape the known_hosts directory.
func ValidID(id string) error {
	if !validID.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("invalid instance id %q", id)
	}
	return nil
}

// Str reads a string override.
func Str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}
