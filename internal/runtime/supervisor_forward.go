//go:build unix

package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// SSHForwardArgs builds the ssh argv that forwards the local unix
// socket to a unix socket on the pod host, without a remote command.
func SSHForwardArgs(cfg *domain.SSHConfig, local, remote string) []string {
	args := []string{
		"-N",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "StreamLocalBindUnlink=yes",
		"-o", "BatchMode=yes",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		"-L", local + ":" + remote,
	}
	args = append(args, ssh.BaseArgs(cfg)...)
	return append(args, fmt.Sprintf("%s@%s", cfg.User, cfg.Host))
}

// SSHForwarder is the real Forwarder: one detached ssh process per
// forward, started in its own session so it outlives the pod CLI.
type SSHForwarder struct {
	// Wait bounds the wait for the local socket (default 10s).
	Wait time.Duration
}

// Start launches ssh under umask 077 and waits for the local socket.
func (f SSHForwarder) Start(
	_ context.Context, cfg *domain.SSHConfig, local, remote string,
) (int, error) {
	wait := f.Wait
	if wait <= 0 {
		wait = 10 * time.Second
	}
	_ = os.Remove(local)
	logPath := local + ".log"
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer logf.Close()

	argv := append([]string{"-c", `umask 077; exec "$@"`, "sh", "ssh"},
		SSHForwardArgs(cfg, local, remote)...)
	cmd := exec.Command("sh", argv...)
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start ssh: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			b, _ := os.ReadFile(logPath)
			return 0, fmt.Errorf("ssh exited: %v: %s", err, strings.TrimSpace(string(b)))
		default:
		}
		if fi, err := os.Stat(local); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return cmd.Process.Pid, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return 0, errors.New("local forward socket did not appear")
}

// Stop signals pid only when its command line is an ssh forwarding
// this local socket; a recycled pid is left alone.
func (SSHForwarder) Stop(pid int, local string) error {
	defer os.Remove(local + ".log")
	defer os.Remove(local)
	if pid <= 0 {
		return nil
	}
	out, _ := exec.Command("ps", "-o", "command=", "-p", fmt.Sprint(pid)).Output()
	line := string(out)
	if !strings.Contains(line, "ssh") || !strings.Contains(line, local) {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for i := 0; i < 30; i++ {
		if syscall.Kill(pid, 0) != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
