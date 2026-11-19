package launch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/model"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

// remoteHarness wires a Service whose pod transport is a scripted
// connector, so no test touches a network or a real pod.
type remoteHarness struct {
	svc    *Service
	runner *fakeRunner
	fwd    *fakeForwarder
	conn   *runtimetest.Conn
	report *Report
	conns  int
}

func newRemote(t *testing.T, conn *runtimetest.Conn) *remoteHarness {
	t.Helper()
	pod := domain.Pod{ID: "1", Name: "alpha", Status: domain.StatusRunning}
	repo := &fakeRepo{pods: []domain.Pod{pod}, active: &pod}
	h := &remoteHarness{
		runner: &fakeRunner{},
		fwd:    &fakeForwarder{},
		conn:   conn,
	}
	h.svc = NewService(repo, &fakeModelLister{}, h.runner, nil, h.fwd)
	h.svc.Connect = func(
		_ context.Context, _ *domain.Pod,
	) (domain.Connector, error) {
		h.conns++
		return h.conn, nil
	}
	h.svc.Report = func(r Report) { h.report = &r }
	return h
}

func okConn() *runtimetest.Conn {
	return &runtimetest.Conn{
		SSH: &domain.SSHConfig{Host: "10.0.0.9", User: "root", Port: 2222},
		Rules: []runtimetest.Rule{
			{Match: "has-session", Reply: runtimetest.Reply{Stdout: "no"}},
			{Match: "command -v", Reply: runtimetest.Reply{Stdout: "/bin/x"}},
		},
	}
}

func TestLaunchDefaultRunsOnPod(t *testing.T) {
	h := newRemote(t, okConn())
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha", Attach: true,
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if h.fwd.remotePort != 0 {
		t.Error("default must not port-forward")
	}
	if h.runner.lastBin != "ssh" {
		t.Fatalf("want ssh attach, ran %q", h.runner.lastBin)
	}
	args := strings.Join(h.runner.lastArgs, " ")
	for _, want := range []string{
		"-t", "-p 2222", "root@10.0.0.9",
		"tmux attach-session -t pod-alpha-claude",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("ssh args missing %q: %s", want, args)
		}
	}
	if !strings.Contains(h.conn.Joined(), "tmux new-session -d -s pod-alpha-claude") {
		t.Errorf("harness not started on pod:\n%s", h.conn.Joined())
	}
	if h.report == nil || h.report.Runtime != "host" ||
		!h.report.Attached || h.report.Session != "pod-alpha-claude" {
		t.Errorf("report = %+v", h.report)
	}
}

func TestLaunchLocalKeepsLocalPath(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Resolver.ModelSvc = readyModelLister()
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", ModelName: "qwen-32b", Local: true,
	})
	if err != nil {
		t.Fatalf("Launch --local: %v", err)
	}
	if h.runner.lastBin != "claude" {
		t.Errorf("want local claude spawn, got %q", h.runner.lastBin)
	}
	if h.fwd.remotePort != 8741 {
		t.Errorf("want port forward, got %d", h.fwd.remotePort)
	}
	if h.conns != 0 || len(h.conn.Calls) != 0 {
		t.Error("--local must not touch the pod transport")
	}
}

func TestLaunchNonHarnessAgentStaysLocal(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Resolver.ModelSvc = readyModelLister()
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "ibr", ModelName: "qwen-32b",
	})
	if err != nil {
		t.Fatalf("Launch ibr: %v", err)
	}
	if h.runner.lastBin != "ibr" || h.conns != 0 {
		t.Errorf("ibr must stay local: bin=%q conns=%d",
			h.runner.lastBin, h.conns)
	}
}

func TestLaunchAllHarnessesRemoteByDefault(t *testing.T) {
	for _, tool := range []string{"claude", "codex", "opencode", "aider", "pi"} {
		t.Run(tool, func(t *testing.T) {
			h := newRemote(t, okConn())
			err := h.svc.Launch(context.Background(), LaunchOptions{
				Tool: tool, PodName: "alpha",
			})
			if err != nil {
				t.Fatalf("Launch %s: %v", tool, err)
			}
			if h.conns != 1 {
				t.Errorf("%s did not run on the pod", tool)
			}
		})
	}
}

func TestLaunchRuntimeForced(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Runtimes = runtime.NewRegistry()
	h.svc.Runtimes.Register(fakeRT{name: "host"})
	h.svc.Runtimes.Register(fakeRT{name: "devvm"})
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "codex", PodName: "alpha", Runtime: "host",
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.report.Runtime != "host" {
		t.Errorf("runtime = %q, want host", h.report.Runtime)
	}
}

func TestLaunchRuntimeFromConfigDefault(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Runtimes = runtime.NewRegistry()
	h.svc.Runtimes.Register(fakeRT{name: "host"})
	h.svc.Runtimes.Register(fakeRT{name: "devvm"})
	h.svc.DefaultRuntime = "host"
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "codex", PodName: "alpha",
	}); err != nil {
		t.Fatal(err)
	}
	if h.report.Runtime != "host" {
		t.Errorf("config default ignored: %q", h.report.Runtime)
	}
	// flag beats config
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "codex", PodName: "alpha", Runtime: "devvm",
	}); err != nil {
		t.Fatal(err)
	}
	if h.report.Runtime != "devvm" {
		t.Errorf("flag must beat config: %q", h.report.Runtime)
	}
}

func TestLaunchAutoPrefersDevvm(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Runtimes = runtime.NewRegistry()
	h.svc.Runtimes.Register(fakeRT{name: "host"})
	h.svc.Runtimes.Register(fakeRT{name: "devvm"})
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha",
	}); err != nil {
		t.Fatal(err)
	}
	if h.report.Runtime != "devvm" {
		t.Errorf("auto picked %q, want devvm", h.report.Runtime)
	}
}

func TestLaunchLocalWithRuntimeIsUsageError(t *testing.T) {
	h := newRemote(t, okConn())
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha", Local: true, Runtime: "host",
	})
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 2 {
		t.Fatalf("want usage error exit 2, got %v", err)
	}
}

func TestLaunchRuntimeOnNonHarnessIsUsageError(t *testing.T) {
	h := newRemote(t, okConn())
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "ibr", PodName: "alpha", Runtime: "host",
	})
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 2 {
		t.Fatalf("want usage error exit 2, got %v", err)
	}
}

func TestLaunchMissingBinaryExit3(t *testing.T) {
	conn := okConn()
	conn.Rules = append([]runtimetest.Rule{{
		Match: "command -v pi",
		Reply: runtimetest.Reply{Err: errors.New("exit 1")},
	}}, conn.Rules...)
	h := newRemote(t, conn)
	err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "pi", PodName: "alpha", Attach: true,
	})
	var oe *output.Error
	if !errors.As(err, &oe) {
		t.Fatalf("want *output.Error, got %T %v", err, err)
	}
	if oe.ExitCode != 3 || !strings.Contains(oe.SuggestedFix, "--local") {
		t.Errorf("envelope = %+v", oe)
	}
	if h.runner.lastBin != "" {
		t.Error("nothing may run when the binary is missing")
	}
	if strings.Contains(conn.Joined(), "new-session") {
		t.Error("no session may start without the binary")
	}
}

func TestLaunchDetachedPrintsAttachNotRun(t *testing.T) {
	h := newRemote(t, okConn())
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha", Attach: false,
	}); err != nil {
		t.Fatal(err)
	}
	if h.runner.lastBin != "" {
		t.Errorf("detached must not attach, ran %q", h.runner.lastBin)
	}
	r := h.report
	if r.Attached ||
		!strings.Contains(r.Attach, "ssh -t") ||
		!strings.Contains(r.Attach, "tmux attach-session -t pod-alpha-claude") ||
		!strings.Contains(r.View, "tmux attach-session -r -t pod-alpha-claude") {
		t.Errorf("report = %+v", r)
	}
}

func TestLaunchNoSSHTransportDoesNotAttach(t *testing.T) {
	conn := okConn()
	conn.SSH = nil
	h := newRemote(t, conn)
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha", Attach: true,
	}); err != nil {
		t.Fatal(err)
	}
	if h.runner.lastBin != "" || h.report.Attached {
		t.Errorf("no SSH: must not attach (ran %q)", h.runner.lastBin)
	}
}

func TestLaunchDryRunDoesNotTouchPod(t *testing.T) {
	h := newRemote(t, okConn())
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha", DryRun: true,
	}); err != nil {
		t.Fatal(err)
	}
	if h.conns != 0 || len(h.conn.Calls) != 0 || h.runner.lastBin != "" {
		t.Error("dry-run must not connect or run anything")
	}
	if h.report == nil || !h.report.DryRun || len(h.report.Steps) < 3 {
		t.Fatalf("report = %+v", h.report)
	}
	if h.report.Session != "pod-alpha-claude" {
		t.Errorf("session = %q", h.report.Session)
	}
}

func TestReportJSONShape(t *testing.T) {
	h := newRemote(t, okConn())
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", PodName: "alpha",
	}); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(h.report)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{
		"pod", "tool", "runtime", "session", "reused",
		"attached", "attach", "view", "dry_run",
	} {
		if _, ok := m[k]; !ok {
			t.Errorf("json missing key %q: %s", k, b)
		}
	}
}

func TestLaunchExtraArgsPassedToHarness(t *testing.T) {
	h := newRemote(t, okConn())
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "aider", PodName: "alpha", ExtraArgs: []string{"--yes"},
	}); err != nil {
		t.Fatal(err)
	}
	all := h.conn.Joined()
	if !strings.Contains(all, "aider --yes") {
		t.Errorf("extra args missing:\n%s", all)
	}
	if strings.Contains(all, "openai-api-base") ||
		strings.Contains(all, "{{port}}") {
		t.Errorf("local-only default args leaked to the pod:\n%s", all)
	}
}

func TestLaunchNoTokensTransported(t *testing.T) {
	h := newRemote(t, okConn())
	h.svc.Resolver.ModelSvc = readyModelLister()
	if err := h.svc.Launch(context.Background(), LaunchOptions{
		Tool: "claude", ModelName: "qwen-32b",
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.conn.Joined(), "sk-test") ||
		strings.Contains(h.conn.Joined(), "API_KEY") {
		t.Errorf("credentials must not cross to the pod:\n%s", h.conn.Joined())
	}
}

// fakeRT is a Runtime that reports its own name and nothing else.
type fakeRT struct{ name string }

func (f fakeRT) Name() string { return f.name }
func (f fakeRT) Available(
	context.Context, domain.Connector, *domain.Pod,
) (bool, string) {
	return true, ""
}
func (f fakeRT) Prepare(
	_ context.Context, _ domain.Connector, s runtime.Spec,
) (runtime.Session, error) {
	return runtime.Session{
		Runtime: f.name, Name: s.Session,
		AttachCmd: "attach " + s.Session,
		ViewCmd:   "view " + s.Session,
	}, nil
}
func (f fakeRT) Stop(
	context.Context, domain.Connector, runtime.Session,
) error {
	return nil
}

func readyModelLister() *fakeModelLister {
	return &fakeModelLister{
		instances: map[string][]model.ModelInstance{
			"alpha": {{
				ModelID: "qwen-32b", Port: 8741,
				APIKey: "sk-test", Status: model.StatusReady,
			}},
		},
	}
}
