package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
	"hop.top/pod/internal/svcreg"
)

const secret = "hsd_SECRETSECRETSECRET_value"

// supConn scripts a healthy pod host and delivers the token file on
// Download, like scp would.
type supConn struct {
	runtimetest.Conn
	mu        sync.Mutex
	downloads [][2]string
	dlSecret  string
}

func (c *supConn) Download(_ context.Context, remote, local string) error {
	c.mu.Lock()
	c.downloads = append(c.downloads, [2]string{remote, local})
	c.mu.Unlock()
	return os.WriteFile(local, []byte(c.dlSecret+"\n"), 0o644)
}

func (c *supConn) SSHConfig() *domain.SSHConfig {
	return &domain.SSHConfig{Host: "podhost", User: "u", Port: 22}
}

func newSupConn(extra ...runtimetest.Rule) *supConn {
	rules := append([]runtimetest.Rule{}, extra...)
	rules = append(rules,
		runtimetest.Rule{Match: `"$HOME"`, Reply: runtimetest.Reply{Stdout: "/home/u"}},
		runtimetest.Rule{Match: "docker info", Reply: runtimetest.Reply{Stdout: "29.8.2\n"}},
		runtimetest.Rule{Match: "docker image inspect", Reply: runtimetest.Reply{Stdout: "sha256:abc\n"}},
		runtimetest.Rule{Match: "docker inspect", Reply: runtimetest.Reply{Err: errExit}},
		runtimetest.Rule{Match: "command -v socat", Reply: runtimetest.Reply{Stdout: "/usr/bin/socat\n"}},
		runtimetest.Rule{Match: "command -v hsd", Reply: runtimetest.Reply{Stdout: "/usr/local/bin/hsd\n"}},
		runtimetest.Rule{Match: "has-session", Reply: runtimetest.Reply{Stdout: "no\n"}},
	)
	return &supConn{Conn: runtimetest.Conn{Rules: rules}, dlSecret: secret}
}

type fakeFwd struct {
	started []string
	stopped []int
	pid     int
	startEr error
	stopEr  error
}

func (f *fakeFwd) Start(_ context.Context, _ *domain.SSHConfig, local, remote string) (int, error) {
	if f.startEr != nil {
		return 0, f.startEr
	}
	f.started = append(f.started, local+" <- "+remote)
	if err := os.WriteFile(local, nil, 0o666); err != nil {
		return 0, err
	}
	return f.pid, nil
}

func (f *fakeFwd) Stop(pid int, local string) error {
	f.stopped = append(f.stopped, pid)
	_ = os.Remove(local)
	return f.stopEr
}

type supEnv struct {
	svc   *runtime.SupervisorService
	fwd   *fakeFwd
	state string
	reg   string
	notes *strings.Builder
}

func newSupEnv(t *testing.T) supEnv {
	t.Helper()
	// unix socket paths are short-limited: keep the state dir under /tmp
	dir, err := os.MkdirTemp("/tmp", "podsup")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	fwd := &fakeFwd{pid: 4242}
	notes := &strings.Builder{}
	reg := filepath.Join(dir, "hop", "registry.json")
	svc := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir:     filepath.Join(dir, "state"),
		RegistryPath: reg,
		Forwarder:    fwd,
		Now:          func() time.Time { return time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC) },
		Sleep:        func(time.Duration) {},
		ReadyTimeout: time.Second,
		Note:         func(f string, a ...any) { notes.WriteString(strings.TrimSpace(fmt.Sprintf(f, a...)) + "\n") },
	})
	return supEnv{svc: svc, fwd: fwd, state: filepath.Join(dir, "state"), reg: reg, notes: notes}
}

func supSpec() runtime.SupervisorSpec {
	return runtime.SupervisorSpec{Pod: "alpha", Workdir: "/srv/proj"}
}

func dcSup() runtime.Runtime {
	return runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: testImage, AllowBuild: false, HSDSrc: "/opt/hsd",
	})
}

func readReg(t *testing.T, path string) *svcreg.Registry {
	t.Helper()
	r, err := svcreg.NewStore(path).Read()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSupervisorStartDevcontainer(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	info, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	all := c.Joined()

	// container: root supervisor, minimal caps, state volume, harness homes
	for _, want := range []string{
		"docker run -d --init",
		"--user 0:0",
		"--cap-drop ALL",
		"--cap-add SETUID", "--cap-add SETGID", "--cap-add KILL", "--cap-add CHOWN",
		"--security-opt no-new-privileges",
		"--name pod-alpha-hsd",
		"-v pod-hsd-state-pod-alpha-hsd:/var/lib/hsd",
		"-v pod-harness-claude:/home/pod/.claude",
		"-v pod-harness-codex:/home/pod/.codex",
		"-v pod-harness-opencode:/home/pod/.local/share/opencode",
		"-v pod-harness-pi:/home/pod/.pi",
		"-v /srv/proj:/srv/proj",
		testImage + " hsd-entrypoint",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	// the state volume is the only thing under /var/lib/hsd; the
	// harness uid never gets a mount of it
	if strings.Contains(all, "--privileged") || strings.Contains(all, "--cap-add ALL") {
		t.Errorf("privileged container:\n%s", all)
	}

	// order: container, ready, mint, forward (registry written last)
	iRun := strings.Index(all, "docker run")
	iReady := strings.Index(all, "/ready")
	iMint := strings.Index(all, "token create")
	if !(iRun >= 0 && iRun < iReady && iReady < iMint) {
		t.Errorf("order wrong run=%d ready=%d mint=%d:\n%s", iRun, iReady, iMint, all)
	}
	if !strings.Contains(all, "--out /tmp/pod-token") {
		t.Errorf("token must go to a file in the sandbox:\n%s", all)
	}

	// forward from the pod-host relay socket to the local socket
	wantLocal := filepath.Join(e.state, "supervisor", "pod-alpha-hsd", "hsd.sock")
	if len(e.fwd.started) != 1 ||
		e.fwd.started[0] != wantLocal+" <- /home/u/.pod/supervisor/pod-alpha-hsd/hsd.sock" {
		t.Errorf("forward = %v", e.fwd.started)
	}
	fi, err := os.Stat(wantLocal)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("local socket %v mode: %v", err, fi)
	}
	if info.Socket != wantLocal || info.Instance != "alpha/devcontainer" || info.PID != 4242 {
		t.Errorf("info = %+v", info)
	}

	// registry entry per the hop format
	r := readReg(t, e.reg)
	ent, ok := r.Get("hsd", "alpha/devcontainer")
	if !ok || len(r.Entries) != 1 {
		t.Fatalf("registry = %+v", r.Entries)
	}
	if ent.Kind != svcreg.KindRemote || ent.Transport != svcreg.TransportUnix ||
		ent.Address != wantLocal || ent.Owner.PID != 4242 || ent.Owner.Forwarder != "ssh" ||
		ent.Health.Status != svcreg.HealthUp {
		t.Errorf("entry = %+v", ent)
	}
	tokPath := filepath.Join(e.state, "supervisor", "pod-alpha-hsd", "token")
	if ent.TokenRef != "file://"+tokPath {
		t.Errorf("token_ref = %q", ent.TokenRef)
	}
	ti, err := os.Stat(tokPath)
	if err != nil || ti.Mode().Perm() != 0o600 {
		t.Errorf("token file %v mode %v", err, ti)
	}
	di, _ := os.Stat(filepath.Dir(tokPath))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("supervisor dir mode %o", di.Mode().Perm())
	}
}

func TestSupervisorTokenNeverLogged(t *testing.T) {
	e := newSupEnv(t)
	// every step answers with the secret on stdout and stderr, as a
	// careless transport might
	leak := runtimetest.Reply{Stdout: secret, Stderr: secret}
	c := newSupConn(
		runtimetest.Rule{Match: "token create", Reply: leak},
		runtimetest.Rule{Match: "pod-token >", Reply: leak},
	)
	info, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	blob := e.notes.String() + info.Instance + info.Socket + info.TokenRef
	raw, _ := os.ReadFile(e.reg)
	blob += string(raw)
	if strings.Contains(blob, secret) {
		t.Fatalf("secret reached notes, info or registry:\n%s", blob)
	}
	// the secret travels file to file; no command line carries it
	if strings.Contains(c.Joined(), secret) {
		t.Fatalf("secret in a command line:\n%s", c.Joined())
	}
	if len(c.downloads) != 1 {
		t.Fatalf("downloads = %v", c.downloads)
	}
	if !strings.HasPrefix(c.downloads[0][0], "/home/u/.pod/supervisor/pod-alpha-hsd/") {
		t.Errorf("download from %q", c.downloads[0][0])
	}
	// the pod-host copy is removed after the download
	if !strings.Contains(c.Joined(), "rm -f /home/u/.pod/supervisor/pod-alpha-hsd/token.tmp") {
		t.Errorf("host copy not removed:\n%s", c.Joined())
	}
}

func TestSupervisorMintFailureDoesNotEchoOutput(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "token create",
		Reply: runtimetest.Reply{Stdout: secret, Stderr: secret, Err: errExit}})
	_, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil {
		t.Fatal("want mint failure")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(e.notes.String(), secret) {
		t.Fatalf("secret in error or notes: %v", err)
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Errorf("entry left after failure: %+v", r.Entries)
	}
}

func TestSupervisorReadyRetriesThenTimesOut(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(
		runtimetest.Rule{Match: "docker logs", Reply: runtimetest.Reply{Stdout: "hsd: boom"}},
		runtimetest.Rule{Match: "/ready", Reply: runtimetest.Reply{Err: errExit}},
	)
	svc := e.svc
	_, err := svc.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "ready") ||
		!strings.Contains(err.Error(), "hsd: boom") {
		t.Fatalf("want ready timeout with container log, got %v", err)
	}
	if len(e.fwd.started) != 0 {
		t.Error("forwarded before ready")
	}
	if strings.Contains(c.Joined(), "token create") {
		t.Error("minted a token before ready")
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Errorf("entry published without a ready supervisor: %+v", r.Entries)
	}
}

func TestSupervisorForwardFailureRollsBack(t *testing.T) {
	e := newSupEnv(t)
	e.fwd.startEr = errors.New("ssh: boom")
	c := newSupConn()
	_, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Errorf("entry left: %+v", r.Entries)
	}
	if _, err := os.Stat(filepath.Join(e.state, "supervisor", "pod-alpha-hsd", "token")); err == nil {
		t.Error("token file left after failed start")
	}
	if !strings.Contains(c.Joined(), "kill") {
		t.Errorf("relay not stopped on rollback:\n%s", c.Joined())
	}
}

func TestSupervisorStopRemovesEntry(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Stop(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Fatalf("entry survived stop: %+v", r.Entries)
	}
	if len(e.fwd.stopped) != 1 || e.fwd.stopped[0] != 4242 {
		t.Errorf("forwarder stops = %v", e.fwd.stopped)
	}
	if !strings.Contains(c.Joined(), "docker stop") {
		t.Errorf("container not stopped:\n%s", c.Joined())
	}
	if !strings.Contains(c.Joined(), "rm -rf /home/u/.pod/supervisor/pod-alpha-hsd") {
		t.Errorf("pod-host supervisor dir not removed:\n%s", c.Joined())
	}
	if _, err := os.Stat(filepath.Join(e.state, "supervisor", "pod-alpha-hsd")); err == nil {
		t.Error("local supervisor dir (token, socket) survived stop")
	}
}

func TestSupervisorStopRemovesEntryEvenWhenStepsFail(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	e.fwd.stopEr = errors.New("kill failed")
	c.Rules = append([]runtimetest.Rule{{Match: "docker stop",
		Reply: runtimetest.Reply{Err: errExit}}}, c.Rules...)
	err := e.svc.Stop(context.Background(), dcSup(), c, supSpec())
	if err == nil {
		t.Fatal("want the step errors reported")
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Fatalf("entry survived a failing stop: %+v", r.Entries)
	}
}

func TestSupervisorStopWithoutStartIsNoop(t *testing.T) {
	e := newSupEnv(t)
	if err := e.svc.Stop(context.Background(), dcSup(), newSupConn(), supSpec()); err != nil {
		t.Fatal(err)
	}
}

func TestSupervisorRestartReplacesEntry(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	for i := 0; i < 2; i++ {
		e.fwd.pid = 100 + i
		if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
			t.Fatal(err)
		}
	}
	r := readReg(t, e.reg)
	ent, _ := r.Get("hsd", "alpha/devcontainer")
	if len(r.Entries) != 1 || ent.Owner.PID != 101 {
		t.Fatalf("entries = %+v", r.Entries)
	}
	// the first forwarder is retired before the second starts
	if len(e.fwd.stopped) != 1 || e.fwd.stopped[0] != 100 {
		t.Errorf("stopped = %v", e.fwd.stopped)
	}
}

func TestSupervisorHostRefusedWithoutInsecureFlag(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	host, _ := runtime.Default().Get("host")
	_, err := e.svc.Start(context.Background(), host, c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("want refusal naming the flag, got %v", err)
	}
	if len(c.Calls) != 0 {
		t.Errorf("host runtime touched before refusal:\n%s", c.Joined())
	}
	if len(e.fwd.started) != 0 {
		t.Error("forwarded")
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Error("published")
	}
}

func TestSupervisorHostWithInsecureFlag(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	host, _ := runtime.Default().Get("host")
	spec := supSpec()
	spec.InsecureSameUser = true
	info, err := e.svc.Start(context.Background(), host, c, spec)
	if err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	if !strings.Contains(all, "hsd serve --insecure-same-user") {
		t.Errorf("host serve must pass the insecure flag:\n%s", all)
	}
	if strings.Contains(all, "socat UNIX-LISTEN") {
		t.Errorf("host socket is reachable directly, no relay:\n%s", all)
	}
	if info.Instance != "alpha/host" {
		t.Errorf("instance = %q", info.Instance)
	}
}

func TestSupervisorInsecureFlagIgnoredOutsideHost(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	spec := supSpec()
	spec.InsecureSameUser = true
	if _, err := e.svc.Start(context.Background(), dcSup(), c, spec); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.Joined(), "insecure-same-user") {
		t.Errorf("isolated runtime must never run insecure:\n%s", c.Joined())
	}
}

func TestSupervisorNeedsSSHTransport(t *testing.T) {
	e := newSupEnv(t)
	c := &noSSHConn{newSupConn()}
	_, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("err = %v", err)
	}
}

type noSSHConn struct{ *supConn }

func (*noSSHConn) SSHConfig() *domain.SSHConfig { return nil }

func TestSupervisorNeedsSocatOnPodHost(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "command -v socat",
		Reply: runtimetest.Reply{Err: errExit}})
	_, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "socat") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(c.Joined(), "docker run") {
		t.Error("started the container before the prerequisite check")
	}
}

func TestSupervisorRuntimeWithoutSupport(t *testing.T) {
	e := newSupEnv(t)
	_, err := e.svc.Start(context.Background(), stubRT{}, newSupConn(), supSpec())
	if err == nil || !strings.Contains(err.Error(), "no supervisor support") {
		t.Fatalf("err = %v", err)
	}
}

type stubRT struct{}

func (stubRT) Name() string { return "stub" }
func (stubRT) Available(context.Context, domain.Connector, *domain.Pod) (bool, string) {
	return true, ""
}
func (stubRT) Prepare(context.Context, domain.Connector, runtime.Spec) (runtime.Session, error) {
	return runtime.Session{}, nil
}
func (stubRT) Stop(context.Context, domain.Connector, runtime.Session) error { return nil }

func TestSupervisorSocketPathTooLong(t *testing.T) {
	e := newSupEnv(t)
	long := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir:     "/tmp/" + strings.Repeat("a", 120),
		RegistryPath: e.reg,
		Forwarder:    e.fwd,
		Sleep:        func(time.Duration) {},
	})
	c := newSupConn()
	_, err := long.Start(context.Background(), dcSup(), c, supSpec())
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(c.Joined(), "docker run") {
		t.Error("started before the path check")
	}
}

// devvm: wired through the VM ssh hop, never verified against a real
// devvm (not vettable before 2026-11-27).
func TestSupervisorDevvmWired(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(
		runtimetest.Rule{Match: "devvm host", Reply: runtimetest.Reply{
			Stdout: "Connect with ssh devvm-proj, ok\nPOD_DIR=/home/u/.pod/devvm/alpha\n"}},
	)
	rt, err := runtime.Default().Get("devvm")
	if err != nil {
		t.Fatal(err)
	}
	info, err := e.svc.Start(context.Background(), rt, c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	for _, want := range []string{
		"-F",
		"devvm-proj",
		"systemctl",
		"hsd",
		"UNIX-LISTEN:/home/u/.pod/supervisor/pod-alpha-hsd/hsd.sock",
		"--out /tmp/pod-token",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "docker") {
		t.Errorf("devvm must not use docker:\n%s", all)
	}
	if info.Instance != "alpha/devvm" {
		t.Errorf("instance = %q", info.Instance)
	}
	if err := e.svc.Stop(context.Background(), rt, c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if r := readReg(t, e.reg); len(r.Entries) != 0 {
		t.Errorf("entry survived stop: %+v", r.Entries)
	}
}

func TestDevcontainerSupervisorReusesRunningContainer(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "docker inspect",
		Reply: runtimetest.Reply{Stdout: "true\n"}})
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.Joined(), "docker run") || strings.Contains(c.Joined(), "docker start") {
		t.Errorf("running container must be reused:\n%s", c.Joined())
	}
}

func TestDevcontainerSupervisorStartsStoppedContainer(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "docker inspect",
		Reply: runtimetest.Reply{Stdout: "false\n"}})
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Joined(), "docker start pod-alpha-hsd") ||
		strings.Contains(c.Joined(), "docker run") {
		t.Errorf("want docker start only:\n%s", c.Joined())
	}
}

// --- harness image -------------------------------------------------

func TestHarnessImageAccountSplit(t *testing.T) {
	df := runtime.HarnessDockerfile()
	for _, want := range []string{
		"useradd -m -u 1001 -s /bin/bash pod",
		"install -d -m 0700 -o root -g root /var/lib/hsd",
		"COPY --from=hsd-build /out/hsd /usr/local/bin/hsd",
		"COPY --from=hsd deploy/entrypoint.sh /usr/local/bin/hsd-entrypoint",
		"HSD_AGENT_USER=pod",
		"AS hsd-build",
	} {
		if !strings.Contains(df, want) {
			t.Errorf("Dockerfile lacks %q", want)
		}
	}
	// default user stays the harness account; root is only granted
	// by `docker run --user 0:0` for the supervisor container
	last := df[strings.LastIndex(df, "USER "):]
	if !strings.HasPrefix(last, "USER pod\n") {
		t.Errorf("final USER = %q", strings.SplitN(last, "\n", 2)[0])
	}
	if strings.Contains(df, "1000") {
		t.Error("stale uid 1000 left in the Dockerfile")
	}
}

func TestHarnessImagePinsEveryBase(t *testing.T) {
	for _, l := range strings.Split(runtime.HarnessDockerfile(), "\n") {
		if !strings.HasPrefix(l, "FROM ") {
			continue
		}
		if !strings.Contains(l, "@sha256:") {
			t.Errorf("base image not digest-pinned: %s", l)
		}
	}
}

func TestDevcontainerBuildPassesHSDSource(t *testing.T) {
	c := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	rt := runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: testImage, AllowBuild: true, HSDSrc: "/opt/hsd src"})
	if _, err := rt.Prepare(context.Background(), c, dcSpec()); err != nil {
		t.Fatal(err)
	}
	var build string
	for _, call := range c.Calls {
		if strings.Contains(call, "docker build") {
			build = call
		}
	}
	if !strings.Contains(build, "--build-context hsd='/opt/hsd src'") {
		t.Errorf("build lacks the hsd context: %.300s", build)
	}
}

func TestDevcontainerBuildNeedsHSDSource(t *testing.T) {
	c := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	rt := runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: testImage, AllowBuild: true})
	_, err := rt.Prepare(context.Background(), c, dcSpec())
	if err == nil || !strings.Contains(err.Error(), runtime.EnvHSDSrc) {
		t.Fatalf("want error naming %s, got %v", runtime.EnvHSDSrc, err)
	}
	if strings.Contains(c.Joined(), "docker build") {
		t.Error("built without the supervisor source")
	}
	ok, why := rt.Available(context.Background(), c, &domain.Pod{})
	if ok || !strings.Contains(why, runtime.EnvHSDSrc) {
		t.Errorf("Available: ok=%v why=%q", ok, why)
	}
}

// --- ssh forwarder ---------------------------------------------------

func TestSSHForwardArgs(t *testing.T) {
	args := runtime.SSHForwardArgs(
		&domain.SSHConfig{Host: "h", User: "u", Port: 2222, KeyPath: "/k"},
		"/l/hsd.sock", "/r/hsd.sock")
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-N",
		"-o ExitOnForwardFailure=yes",
		"-o StreamLocalBindUnlink=yes",
		"-o BatchMode=yes",
		"-L /l/hsd.sock:/r/hsd.sock",
		"-p 2222", "-i /k",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	if args[len(args)-1] != "u@h" {
		t.Errorf("target not last: %v", args)
	}
}
