//go:build unix

package runtime_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
)

// TestMain lets the test binary stand in for the pod binary: the
// detached bridge helper SSHBridge starts is `<exe> supervisor bridge
// ...`.
func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "supervisor" && os.Args[2] == "bridge" {
		if err := runtime.BridgeMain(os.Args[3:]); err != nil {
			os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func shCmd(script string) func(context.Context) *exec.Cmd {
	return func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", script)
	}
}

func tmpDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "podbr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// startServer listens on <dir>/s and serves until the test ends or
// the returned cancel runs; done closes when Serve returns.
func startServer(t *testing.T, srv *runtime.BridgeServer) (sock string, cancel func(), done chan struct{}) {
	t.Helper()
	sock = filepath.Join(tmpDir(t), "s")
	ln, err := runtime.ListenBridge(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-done })
	return sock, cancel, done
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func procCmdline(pid int) string {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil && len(b) > 0 {
		return strings.ReplaceAll(string(b), "\x00", " ")
	}
	out, _ := exec.Command("ps", "-o", "command=", "-p", fmt.Sprint(pid)).Output()
	return string(out)
}

func waitGone(t *testing.T, pid int, what string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s (pid %d) still running", what, pid)
}

func readPid(t *testing.T, path string) int {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, err := os.ReadFile(path); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				return n
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", path)
	return 0
}

func roundTrip(t *testing.T, sock, msg string) string {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	_ = c.(*net.UnixConn).CloseWrite()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, err := io.ReadAll(c)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBridgeServerPipesFullDuplexWithHalfClose(t *testing.T) {
	sock, _, _ := startServer(t, &runtime.BridgeServer{Command: shCmd("cat")})
	if got := roundTrip(t, sock, "hello"); got != "hello" {
		t.Fatalf("got %q", got)
	}
}

func TestBridgeServerSocketIs0600(t *testing.T) {
	sock, _, _ := startServer(t, &runtime.BridgeServer{Command: shCmd("cat")})
	fi, err := os.Stat(sock)
	if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket: %v %v", err, fi)
	}
}

func TestBridgeServerOneCommandPerConnection(t *testing.T) {
	// each connection gets its own process: the replies carry its pid
	sock, _, _ := startServer(t, &runtime.BridgeServer{Command: shCmd("echo $$; cat >/dev/null")})
	a, b := roundTrip(t, sock, "x"), roundTrip(t, sock, "y")
	if strings.TrimSpace(a) == "" || a == b {
		t.Fatalf("connections shared a process: %q %q", a, b)
	}
}

func TestBridgeServerKillsCommandWhenClientCloses(t *testing.T) {
	pidf := filepath.Join(tmpDir(t), "pid")
	sock, _, _ := startServer(t, &runtime.BridgeServer{
		Grace:   200 * time.Millisecond,
		Command: shCmd("echo $$ > " + pidf + "; exec sleep 300"),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, pidf)
	c.Close()
	waitGone(t, pid, "per-connection command after client close")
}

func TestBridgeServerKillsCommandWhenCommandSideStalls(t *testing.T) {
	// the client writes then goes away mid-response: the write to it
	// fails and the command must not outlive the connection
	pidf := filepath.Join(tmpDir(t), "pid")
	sock, _, _ := startServer(t, &runtime.BridgeServer{
		Grace:   200 * time.Millisecond,
		Command: shCmd("echo $$ > " + pidf + "; while :; do echo tick; sleep 0.05; done"),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, pidf)
	c.Close()
	waitGone(t, pid, "streaming command after client close")
}

func TestBridgeServerShutdownKillsInFlightAndRemovesSocket(t *testing.T) {
	pidf := filepath.Join(tmpDir(t), "pid")
	sock, cancel, done := startServer(t, &runtime.BridgeServer{
		Grace:   time.Minute,
		Command: shCmd("echo $$ > " + pidf + "; exec sleep 300"),
	})
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pid := readPid(t, pidf)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
	waitGone(t, pid, "in-flight command after shutdown")
	if _, err := os.Stat(sock); err == nil {
		t.Error("socket left after shutdown")
	}
}

func TestBridgeSSHArgs(t *testing.T) {
	args := runtime.BridgeSSHArgs(
		&domain.SSHConfig{Host: "h", User: "u", Port: 2222, KeyPath: "/k"},
		"/s/cm", "docker exec -i c hsd bridge --socket /run/hsd/hsd.sock")
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-T",
		"-o BatchMode=yes",
		"-o ControlMaster=auto",
		"-o ControlPath=/s/cm",
		"-o ControlPersist=",
		"-p 2222", "-i /k",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	n := len(args)
	if args[n-2] != "u@h" || args[n-1] != "docker exec -i c hsd bridge --socket /run/hsd/hsd.sock" {
		t.Errorf("target and command must be last: %v", args)
	}
	if strings.Contains(joined, "-L ") || strings.Contains(joined, "-N") {
		t.Errorf("no port forward any more: %s", joined)
	}
}

// fakeSSH writes an ssh stand-in that runs its last argument (the
// remote command) locally and records its own pid.
func fakeSSH(t *testing.T) string {
	t.Helper()
	p := filepath.Join(tmpDir(t), "ssh")
	script := "#!/bin/sh\nfor a; do c=\"$a\"; done\nexec sh -c \"$c\"\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSSHBridgeDetachedHelper(t *testing.T) {
	dir := tmpDir(t)
	local := filepath.Join(dir, "hsd.sock")
	b := runtime.SSHBridge{Exe: os.Args[0], SSHBin: fakeSSH(t)}
	pid, err := b.Start(context.Background(),
		&domain.SSHConfig{Host: "h", User: "u", Port: 22}, local, "cat")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Stop(pid, local) })

	fi, err := os.Stat(local)
	if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket: %v %v", err, fi)
	}
	// the returned pid is the listener itself, in its own session
	out := procCmdline(pid)
	if !strings.Contains(out, "supervisor bridge") || !strings.Contains(out, local) {
		t.Fatalf("pid %d is not the bridge helper: %q", pid, out)
	}
	if sid, err := getsid(pid); err != nil || sid != pid {
		t.Errorf("helper not a session leader: sid=%d err=%v", sid, err)
	}
	if got := roundTrip(t, local, "ping"); got != "ping" {
		t.Fatalf("through helper: %q", got)
	}

	if err := b.Stop(pid, local); err != nil {
		t.Fatal(err)
	}
	waitGone(t, pid, "bridge helper after Stop")
	if _, err := os.Stat(local); err == nil {
		t.Error("socket survived Stop")
	}
}

func TestSSHBridgeStopSparesRecycledPid(t *testing.T) {
	sleeper := exec.Command("sleep", "30")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() }()
	local := filepath.Join(tmpDir(t), "hsd.sock")
	if err := (runtime.SSHBridge{}).Stop(sleeper.Process.Pid, local); err != nil {
		t.Fatal(err)
	}
	if !alive(sleeper.Process.Pid) {
		t.Fatal("Stop signalled a pid that is not the bridge helper")
	}
}

func TestSSHBridgeStartFailsWhenHelperExits(t *testing.T) {
	local := filepath.Join(tmpDir(t), "hsd.sock")
	b := runtime.SSHBridge{Exe: "/bin/false", SSHBin: "ssh", Wait: 5 * time.Second}
	_, err := b.Start(context.Background(),
		&domain.SSHConfig{Host: "h", User: "u"}, local, "cat")
	if err == nil {
		t.Fatal("want failure")
	}
}

// --- ssh destination and options come from SSHConfig -----------------

func bridgeCfgs() map[string]*domain.SSHConfig {
	return map[string]*domain.SSHConfig{
		"pinned cloud": {
			Host: "203.0.113.7", User: "root", Port: 22, KeyPath: "/k",
			KnownHostsFile: "/kh/known_hosts", HostKeyPolicy: "accept-new",
			HostKeyAlias: "hetzner-42",
		},
		"alias only": {Host: "devbox"},
		"proxy": {
			Host: "run-1", User: "u", ProxyCommand: "openssl s_client -quiet -connect gw:443",
		},
	}
}

// wantArgs is what every ssh pod runs against cfg must carry.
func wantArgs(cfg *domain.SSHConfig) []string {
	w := append([]string{}, cfg.HostKeyArgs()...)
	w = append(w, cfg.ProxyArgs()...)
	return w
}

func hasSeq(args, seq []string) bool {
	for i := 0; i+len(seq) <= len(args); i++ {
		ok := true
		for j := range seq {
			if args[i+j] != seq[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestBridgeSSHArgsUseConfigDerivedOptions(t *testing.T) {
	for name, cfg := range bridgeCfgs() {
		args := runtime.BridgeSSHArgs(cfg, "/s/cm", "hsd bridge")
		n := len(args)
		if args[n-2] != cfg.Target() || args[n-1] != "hsd bridge" {
			t.Errorf("%s: destination/command not last: %v", name, args)
		}
		for _, pair := range [][]string{cfg.HostKeyArgs(), cfg.ProxyArgs()} {
			if len(pair) > 0 && !hasSeq(args, pair) {
				t.Errorf("%s: missing %v in %v", name, pair, args)
			}
		}
		if cfg.KnownHostsFile != "" {
			for _, bad := range []string{"StrictHostKeyChecking=no", "UserKnownHostsFile=/dev/null"} {
				if slices.Contains(args, bad) {
					t.Errorf("%s: lax option %q: %v", name, bad, args)
				}
			}
		}
		if !hasSeq(args, []string{"-o", "ControlMaster=auto"}) {
			t.Errorf("%s: no ControlMaster: %v", name, args)
		}
	}
	if a := runtime.BridgeSSHArgs(bridgeCfgs()["alias only"], "/s/cm", "x"); strings.Contains(strings.Join(a, " "), "@") {
		t.Errorf("alias-only destination must have no user@: %v", a)
	}
}

// recordingSSH writes its argv, one per line, to out and then runs
// its last argument like fakeSSH.
func recordingSSH(t *testing.T, out string) string {
	t.Helper()
	p := filepath.Join(tmpDir(t), "ssh")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + out + "\nfor a; do c=\"$a\"; done\nexec sh -c \"$c\"\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSSHBridgeHelperPassesFullConfigToSSH(t *testing.T) {
	for name, cfg := range bridgeCfgs() {
		t.Run(name, func(t *testing.T) {
			dir := tmpDir(t)
			rec := filepath.Join(dir, "argv")
			local := filepath.Join(dir, "hsd.sock")
			b := runtime.SSHBridge{Exe: os.Args[0], SSHBin: recordingSSH(t, rec)}
			pid, err := b.Start(context.Background(), cfg, local, "cat")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = b.Stop(pid, local) })
			if got := roundTrip(t, local, "x"); got != "x" {
				t.Fatalf("round trip %q", got)
			}
			raw, err := os.ReadFile(rec)
			if err != nil {
				t.Fatal(err)
			}
			argv := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
			for _, pair := range [][]string{cfg.HostKeyArgs(), cfg.ProxyArgs()} {
				if len(pair) > 0 && !hasSeq(argv, pair) {
					t.Errorf("helper ssh lacks %v: %v", pair, argv)
				}
			}
			if argv[len(argv)-2] != cfg.Target() {
				t.Errorf("destination = %q, want %q", argv[len(argv)-2], cfg.Target())
			}
			if cfg.Port != 0 && cfg.Port != 22 && !hasSeq(argv, []string{"-p", fmt.Sprint(cfg.Port)}) {
				t.Errorf("port lost: %v", argv)
			}
			if cfg.KeyPath != "" && !hasSeq(argv, []string{"-i", cfg.KeyPath}) {
				t.Errorf("key lost: %v", argv)
			}
		})
	}
}
