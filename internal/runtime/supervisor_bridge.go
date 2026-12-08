//go:build unix

package runtime

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// The bridge makes the supervisor reachable on a local unix socket
// without socat or `ssh -L` and without anything but ssh on the pod
// host: a detached pod helper (`pod supervisor bridge`) listens on the
// socket and, for every accepted connection, runs
// `ssh <pod host> <bridge cmd>` and pipes the connection to that
// process's stdio. The bridge command ends in `hsd bridge`, which
// pipes its stdio to the supervisor socket inside the sandbox.

// BridgeSSHArgs builds the argv of the ssh that carries one
// connection: no tty, no prompts, multiplexed over one master per
// bridge (a new connection costs a session on the master, not a
// handshake).
func BridgeSSHArgs(cfg *domain.SSHConfig, control, bridgeCmd string) []string {
	cp := control
	if strings.ContainsAny(cp, " \t") {
		cp = `"` + cp + `"`
	}
	args := []string{
		"-T",
		"-o", "BatchMode=yes",
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + cp,
		"-o", "ControlPersist=60",
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
	}
	args = append(args, ssh.BaseArgs(cfg)...)
	return append(args, cfg.Target(), bridgeCmd)
}

// ListenBridge binds the local unix socket, mode 0600, replacing a
// stale one. The directory is 0700 as well, so the socket is never
// reachable by another account in between.
func ListenBridge(path string) (*net.UnixListener, error) {
	_ = os.Remove(path)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// BridgeServer pipes every accepted connection to the stdio of its own
// command.
type BridgeServer struct {
	// Command returns the not-yet-started command for one connection.
	// ctx ends the command when the server shuts down.
	Command func(ctx context.Context) *exec.Cmd
	// Grace is how long the command may keep running after the client
	// stopped sending (closed or half-closed) before it is killed; the
	// command normally ends by itself once the supervisor closes the
	// socket. Default 15s.
	Grace time.Duration
	// Log receives each command's stderr (default: discarded).
	Log io.Writer
}

// Serve accepts on ln until ctx ends, then closes ln (removing the
// socket file), kills every command still running and waits for the
// handlers.
func (b *BridgeServer) Serve(ctx context.Context, ln *net.UnixListener) error {
	var wg sync.WaitGroup
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	defer wg.Wait()
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.handle(ctx, c)
		}()
	}
}

func (b *BridgeServer) handle(ctx context.Context, c *net.UnixConn) {
	defer c.Close()
	grace := b.Grace
	if grace <= 0 {
		grace = 15 * time.Second
	}
	cmd := b.Command(ctx)
	// Own process group so one signal reaches the command and anything
	// it spawned; Cancel (shutdown) uses the same.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	if b.Log != nil {
		cmd.Stderr = b.Log
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		if b.Log != nil {
			fmt.Fprintf(b.Log, "bridge: start command: %v\n", err)
		}
		return
	}

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		_, _ = io.Copy(in, c)
		_ = in.Close()
	}()
	// The command is killed when the client has been gone for Grace.
	stop := make(chan struct{})
	go func() {
		select {
		case <-clientDone:
		case <-stop:
			return
		}
		t := time.NewTimer(grace)
		defer t.Stop()
		select {
		case <-t.C:
			_ = killGroup(cmd)
		case <-stop:
		}
	}()
	// Command to client. A failed write means the client is gone:
	// kill at once instead of waiting for the grace period.
	if _, err := io.Copy(c, out); err != nil {
		_ = killGroup(cmd)
	} else {
		_ = c.CloseWrite()
	}
	close(stop)
	// stdout ended: reap the command, killing it if it lingers.
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = killGroup(cmd)
		<-done
	}
}

func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil &&
		!errors.Is(err, syscall.ESRCH) {
		return cmd.Process.Kill()
	}
	return nil
}

// BridgeMain is the body of the hidden `pod supervisor bridge`
// command: the long-lived helper. args are the flags after the
// command name.
func BridgeMain(args []string) error {
	fs := flag.NewFlagSet("supervisor bridge", flag.ContinueOnError)
	var (
		listen, control, sshBin, host, user, key, cmdline string
		proxy, knownHosts, policy, alias                  string
		port                                              int
	)
	fs.StringVar(&listen, "listen", "", "local unix socket")
	fs.StringVar(&control, "control", "", "ssh ControlPath")
	fs.StringVar(&sshBin, "ssh-bin", "ssh", "ssh binary")
	fs.StringVar(&host, "host", "", "pod host")
	fs.StringVar(&user, "user", "", "pod host user")
	fs.IntVar(&port, "port", 0, "pod host ssh port")
	fs.StringVar(&key, "key", "", "ssh identity file")
	fs.StringVar(&proxy, "proxy-command", "", "ssh ProxyCommand")
	fs.StringVar(&knownHosts, "known-hosts", "", "pinned known_hosts file")
	fs.StringVar(&policy, "host-key-policy", "", "StrictHostKeyChecking with --known-hosts")
	fs.StringVar(&alias, "host-key-alias", "", "HostKeyAlias")
	fs.StringVar(&cmdline, "cmd", "", "command to run on the pod host")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if listen == "" || control == "" || host == "" || cmdline == "" {
		return errors.New("--listen, --control, --host and --cmd are required")
	}
	cfg := &domain.SSHConfig{
		Host: host, User: user, Port: port, KeyPath: key,
		ProxyCommand: proxy, KnownHostsFile: knownHosts,
		HostKeyPolicy: policy, HostKeyAlias: alias,
	}

	syscall.Umask(0o077)
	ln, err := ListenBridge(listen)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	srv := &BridgeServer{
		Log: os.Stderr,
		Command: func(ctx context.Context) *exec.Cmd {
			return exec.CommandContext(ctx, sshBin, BridgeSSHArgs(cfg, control, cmdline)...)
		},
	}
	err = srv.Serve(ctx, ln)
	// Retire the multiplexing master with the bridge.
	closeMaster(sshBin, control)
	return err
}

// closeMaster asks the ssh master on control to exit; nothing to do
// when there is none.
func closeMaster(sshBin, control string) {
	if _, err := os.Stat(control); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, sshBin,
		"-o", "ControlPath="+control, "-O", "exit", "bridge").Run()
}

// SSHBridge is the real Bridge: one detached pod helper per bridge,
// started in its own session so it outlives the pod CLI.
type SSHBridge struct {
	// Exe is the pod binary to run as the helper (default: this one).
	Exe string
	// SSHBin is the ssh the helper runs (default "ssh").
	SSHBin string
	// Wait bounds the wait for the local socket (default 10s).
	Wait time.Duration
}

// Start launches the helper and waits for the local socket. The
// returned pid is the helper's.
func (f SSHBridge) Start(
	_ context.Context, cfg *domain.SSHConfig, local, bridgeCmd string,
) (int, error) {
	wait := f.Wait
	if wait <= 0 {
		wait = 10 * time.Second
	}
	exe := f.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return 0, fmt.Errorf("locate the pod binary: %w", err)
		}
	}
	sshBin := f.SSHBin
	if sshBin == "" {
		sshBin = "ssh"
	}
	if _, err := exec.LookPath(sshBin); err != nil {
		return 0, fmt.Errorf("%s not found on this machine (it carries the supervisor bridge): %w", sshBin, err)
	}
	_ = os.Remove(local)
	logPath := local + ".log"
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer logf.Close()

	args := []string{"supervisor", "bridge",
		"--listen", local,
		"--control", controlPath(local),
		"--host", cfg.Host,
		"--port", fmt.Sprint(cfg.Port),
		"--cmd", bridgeCmd,
	}
	// Every field that shapes the ssh invocation travels to the
	// helper, which rebuilds the argv from the same SSHConfig the
	// rest of pod uses (Target, HostKeyArgs, ProxyArgs, port, key).
	for _, o := range [][2]string{
		{"--user", cfg.User}, {"--key", cfg.KeyPath},
		{"--proxy-command", cfg.ProxyCommand},
		{"--known-hosts", cfg.KnownHostsFile},
		{"--host-key-policy", cfg.HostKeyPolicy},
		{"--host-key-alias", cfg.HostKeyAlias},
	} {
		if o[1] != "" {
			args = append(args, o[0], o[1])
		}
	}
	if f.SSHBin != "" {
		args = append(args, "--ssh-bin", f.SSHBin)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start bridge helper: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			b, _ := os.ReadFile(logPath)
			return 0, fmt.Errorf("bridge helper exited: %v: %s", err, strings.TrimSpace(string(b)))
		default:
		}
		if fi, err := os.Stat(local); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return cmd.Process.Pid, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return 0, errors.New("local bridge socket did not appear")
}

// Stop signals pid only when its command line is a bridge helper on
// this local socket; a recycled pid is left alone. It then removes the
// socket and log and retires the ssh master.
func (f SSHBridge) Stop(pid int, local string) error {
	defer os.Remove(local + ".log")
	defer os.Remove(local)
	sshBin := f.SSHBin
	if sshBin == "" {
		sshBin = "ssh"
	}
	defer closeMaster(sshBin, controlPath(local))
	if pid <= 0 {
		return nil
	}
	line := procCmdline(pid)
	if !strings.Contains(line, "supervisor bridge") || !strings.Contains(line, local) {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for i := 0; i < 50; i++ {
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

func procCmdline(pid int) string {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil && len(b) > 0 {
		return strings.ReplaceAll(string(b), "\x00", " ")
	}
	out, _ := exec.Command("ps", "-o", "command=", "-p", fmt.Sprint(pid)).Output()
	return string(out)
}
