package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

// fakeSup records every call the CLI makes into the supervisor
// service and reports the pod's status at that moment, so ordering
// against the adapter transition is observable.
type fakeSup struct {
	app      *cli.App
	calls    []string
	specs    []runtime.SupervisorSpec
	conns    []domain.Connector
	statusAt []string
	startErr error
	stopErr  error
	status   runtime.SupervisorStatus
	// startOutdated is what Start reports for a reused container.
	startOutdated *bool
	recreate      runtime.RecreateResult
	recreateErr   error
}

func (f *fakeSup) podStatus(name string) string {
	pods, _ := f.app.Comp.Repo.List(context.Background(), kitQuery())
	for _, p := range pods {
		if p.Name == name {
			return p.Status.String()
		}
	}
	return "?"
}

func (f *fakeSup) rec(what string, c domain.Connector, spec runtime.SupervisorSpec) {
	f.calls = append(f.calls, what+" "+spec.Pod)
	f.specs = append(f.specs, spec)
	f.conns = append(f.conns, c)
	f.statusAt = append(f.statusAt, f.podStatus(spec.Pod))
}

func (f *fakeSup) Start(_ context.Context, _ runtime.Runtime, c domain.Connector, spec runtime.SupervisorSpec) (runtime.SupervisorInfo, error) {
	f.rec("start", c, spec)
	if f.startErr != nil {
		return runtime.SupervisorInfo{}, f.startErr
	}
	return runtime.SupervisorInfo{
		Instance: spec.Pod + "/devcontainer", Runtime: "devcontainer",
		Socket: "/tmp/x/hsd.sock", TokenRef: "file:///tmp/x/token", PID: 77,
		Outdated: f.startOutdated,
	}, nil
}

func (f *fakeSup) Recreate(_ context.Context, _ runtime.Runtime, c domain.Connector, spec runtime.SupervisorSpec) (runtime.RecreateResult, error) {
	f.rec("recreate", c, spec)
	if f.recreateErr != nil {
		return runtime.RecreateResult{}, f.recreateErr
	}
	r := f.recreate
	r.Container = spec.Name()
	return r, nil
}

func (f *fakeSup) Stop(_ context.Context, _ runtime.Runtime, c domain.Connector, spec runtime.SupervisorSpec) error {
	f.rec("stop", c, spec)
	return f.stopErr
}

func (f *fakeSup) Status(_ context.Context, _ runtime.Runtime, c domain.Connector, spec runtime.SupervisorSpec) (runtime.SupervisorStatus, error) {
	f.rec("status", c, spec)
	st := f.status
	st.Instance = spec.Pod + "/devcontainer"
	st.Runtime = "devcontainer"
	return st, nil
}

type supCLI struct {
	app  *cli.App
	sup  *fakeSup
	conn *runtimetest.Conn
	hits int
	hErr error
	dir  string
}

func newSupCLI(t *testing.T) *supCLI {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := &supCLI{dir: t.TempDir(), conn: &runtimetest.Conn{}}
	e.app = testApp(t)
	e.sup = &fakeSup{app: e.app}
	e.app.Supervisor = e.sup
	e.app.Secrets = &runtime.SecretStore{Dir: filepath.Join(e.dir, "secrets")}
	e.app.SecretHost = func(_ context.Context, pod, rt string) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error) {
		e.hits++
		if e.hErr != nil {
			return nil, nil, runtime.SupervisorSpec{}, e.hErr
		}
		r, err := runtime.Default().Get(rt)
		return r, e.conn, runtime.SupervisorSpec{Pod: pod}, err
	}
	return e
}

func (e *supCLI) mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run(t, e.app, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func (e *supCLI) untouched(t *testing.T, why string) {
	t.Helper()
	if len(e.sup.calls) != 0 || e.hits != 0 || len(e.conn.Calls) != 0 {
		t.Errorf("%s: supervisor touched: calls=%v hits=%d exec=%v",
			why, e.sup.calls, e.hits, e.conn.Calls)
	}
}

// --- A: opt-in lifecycle ---

func TestLifecycleSpecOffUnchanged(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "plain", "--provider", "mock")
	e.mustRun(t, "stop", "plain")
	e.mustRun(t, "start", "plain")
	e.mustRun(t, "destroy", "plain", "--force")
	e.untouched(t, "pod without the field")
}

func TestShowSpecOffHasNoSupervisorKey(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "plain", "--provider", "mock")
	for _, f := range []string{"json", "yaml", "table"} {
		out := e.mustRun(t, "show", "plain", "--format", f)
		if strings.Contains(strings.ToLower(out), "supervisor") {
			t.Errorf("%s show mentions supervisor for an off pod:\n%s", f, out)
		}
	}
	e.untouched(t, "show of an off pod")
}

func TestStartBringsSupervisorUpAfterAdapterStart(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.calls, e.sup.statusAt = nil, nil
	e.mustRun(t, "start", "on")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "start on" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
	if e.sup.statusAt[0] != "running" {
		t.Errorf("supervisor up ran while the pod was %q, want after the adapter start", e.sup.statusAt[0])
	}
	if e.sup.conns[0] != domain.Connector(e.conn) {
		t.Error("supervisor not driven through the resolved pod-host connector")
	}
}

func TestStopBringsSupervisorDownBeforeAdapterStop(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.sup.calls, e.sup.statusAt = nil, nil
	e.mustRun(t, "stop", "on")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "stop on" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
	if e.sup.statusAt[0] != "running" {
		t.Errorf("supervisor down ran when the pod was %q, want before the adapter stop", e.sup.statusAt[0])
	}
}

func TestStartPassesDeclaredSecrets(t *testing.T) {
	e := newSupCLI(t)
	d := runtime.DeclaredSecret{Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: "/abs/tok"}}
	if err := e.app.Secrets.Put("on", d); err != nil {
		t.Fatal(err)
	}
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.mustRun(t, "start", "on")
	if len(e.sup.specs) == 0 {
		t.Fatal("supervisor not started")
	}
	last := e.sup.specs[len(e.sup.specs)-1]
	if len(last.Secrets) != 1 || last.Secrets[0].Env != "CLAUDE_CODE_OAUTH_TOKEN" {
		t.Errorf("secrets = %+v", last.Secrets)
	}
}

func TestStartSupervisorFailureIsLoudButPodStays(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.startErr = errors.New("ready timeout")
	out, err := run(t, e.app, "start", "on")
	if err == nil || !strings.Contains(err.Error()+out, "supervisor") ||
		!strings.Contains(err.Error()+out, "ready timeout") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if got := e.sup.podStatus("on"); got != "running" {
		t.Errorf("pod status = %q, want running (the adapter start happened)", got)
	}
}

func TestStopSupervisorFailureStillStopsPod(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.sup.stopErr = errors.New("docker gone")
	out, err := run(t, e.app, "stop", "on")
	if err != nil {
		t.Fatalf("stop failed: %v\n%s", err, out)
	}
	if got := e.sup.podStatus("on"); got != "stopped" {
		t.Errorf("pod status = %q, want stopped", got)
	}
	if !strings.Contains(out, "docker gone") {
		t.Errorf("failure not surfaced:\n%s", out)
	}
}

func TestDestroyReleasesSupervisorState(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "destroy", "on", "--force")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "stop on" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
	if e.sup.statusAt[0] != "running" {
		t.Errorf("teardown ran after the pod was gone/changed: %q", e.sup.statusAt[0])
	}
}

func TestDestroyReleasesLocalStateWhenHostUnreachable(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.hErr = errors.New("no route to pod")
	e.mustRun(t, "destroy", "on", "--force")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "stop on" {
		t.Fatalf("a dangling registry entry would remain: calls = %v", e.sup.calls)
	}
	if e.sup.conns[0] != nil {
		t.Errorf("conn = %v, want nil (local cleanup only)", e.sup.conns[0])
	}
}

func TestLifecycleDryRunsTouchNothing(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.mustRun(t, "stop", "on")
	e.sup.calls, e.hits = nil, 0
	for _, verb := range []string{"start", "stop", "destroy"} {
		out := e.mustRun(t, verb, "on", "--dry-run")
		if !strings.Contains(out, "supervisor") {
			t.Errorf("%s plan omits the supervisor effect:\n%s", verb, out)
		}
	}
	e.untouched(t, "dry-runs")
	if got := e.sup.podStatus("on"); got != "stopped" {
		t.Errorf("dry-run changed the pod: %q", got)
	}
}

func TestCreateSupervisorFromSpecFileAndFlag(t *testing.T) {
	e := newSupCLI(t)
	f := filepath.Join(t.TempDir(), "pod.yaml")
	if err := os.WriteFile(f, []byte("name: fromfile\nprovider: mock\nsupervisor: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.mustRun(t, "create", "-f", f)
	e.mustRun(t, "create", "flagged", "--provider", "mock", "--supervisor")
	// cobra keeps flag values between in-process runs: a fresh app
	// proves the default.
	e2 := newSupCLI(t)
	e2.mustRun(t, "create", "default", "--provider", "mock")
	want := map[string]bool{"fromfile": true, "flagged": true, "default": false}
	pods, _ := e.app.Comp.Repo.List(context.Background(), kitQuery())
	p2, _ := e2.app.Comp.Repo.List(context.Background(), kitQuery())
	pods = append(pods, p2...)
	seen := 0
	for _, p := range pods {
		if w, ok := want[p.Name]; ok {
			seen++
			if p.Spec.Supervisor != w {
				t.Errorf("%s: Supervisor = %v, want %v", p.Name, p.Spec.Supervisor, w)
			}
		}
	}
	if seen != 3 {
		t.Errorf("found %d of 3 pods", seen)
	}
}

// --- B: pod supervisor up|down|status ---

func TestSupervisorUpStartsAndReports(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock") // flag independent
	d := runtime.DeclaredSecret{Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: "/abs/tok"}}
	_ = e.app.Secrets.Put("any", d)
	out := e.mustRun(t, "supervisor", "up", "any", "--format", "json")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "start any" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
	if len(e.sup.specs[0].Secrets) != 1 {
		t.Errorf("declared secrets not passed: %+v", e.sup.specs[0])
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, k := range []string{"pod", "runtime", "instance", "socket", "pid"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("up json lacks %q: %s", k, out)
		}
	}
	if strings.Contains(out, "token") {
		t.Errorf("up output names a token: %s", out)
	}
}

func TestSupervisorUpDefaultsToActivePod(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "act", "--provider", "mock")
	e.mustRun(t, "supervisor", "up")
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "start act" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
}

func TestSupervisorUpDryRun(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	out := e.mustRun(t, "supervisor", "up", "any", "--dry-run")
	e.untouched(t, "up --dry-run")
	if !strings.Contains(out, "pod supervisor up") {
		t.Errorf("plan:\n%s", out)
	}
}

func TestSupervisorRuntimeRefusals(t *testing.T) {
	for _, rt := range []string{"host", "nope"} {
		e := newSupCLI(t)
		e.mustRun(t, "create", "any", "--provider", "mock")
		for _, verb := range []string{"up", "down", "status"} {
			args := []string{"supervisor", verb, "any", "--runtime", rt}
			if verb == "down" {
				args = append(args, "--confirm", "yes")
			}
			out, err := run(t, e.app, args...)
			if err == nil {
				t.Errorf("%v accepted\n%s", args, out)
				continue
			}
			if exitCode(err) != 2 || !strings.Contains(err.Error(), "supported") && !strings.Contains(err.Error(), "runtime") {
				t.Errorf("%v: exit %d err %v", args, exitCode(err), err)
			}
		}
		e.untouched(t, "refused runtime "+rt)
	}
}

func TestSupervisorDownNeedsConfirmationOffTTY(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	_, _, err := runWrapped(t, e.app, "supervisor", "down", "any")
	if err == nil {
		t.Fatal("down ran without confirmation on a non-TTY")
	}
	e.untouched(t, "unconfirmed down")
}

func TestSupervisorDownConfirmedStops(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	_, errOut, err := runWrapped(t, e.app, "supervisor", "down", "any", "--confirm", "yes")
	if err != nil {
		t.Fatalf("%v %s", err, errOut)
	}
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "stop any" {
		t.Fatalf("calls = %v", e.sup.calls)
	}
}

func TestSupervisorDownDryRun(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	out := e.mustRun(t, "supervisor", "down", "any", "--dry-run")
	e.untouched(t, "down --dry-run")
	if !strings.Contains(out, "live sessions") {
		t.Errorf("plan lacks the session warning:\n%s", out)
	}
}

func TestSupervisorStatusJSONShape(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock", "--supervisor")
	for _, n := range []string{"a", "b"} {
		_ = e.app.Secrets.Put("any", runtime.DeclaredSecret{Harness: "codex", Env: "OPENAI_API_KEY",
			Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: "/abs/" + n}})
	}
	yes := true
	e.sup.status = runtime.SupervisorStatus{
		Exists: true, Running: true, Image: "sha256:old", ConfiguredImage: "sha256:new",
		Outdated: &yes, Endpoint: "/tmp/x/hsd.sock", Registry: true, BridgePID: 9,
	}
	out := e.mustRun(t, "supervisor", "status", "any", "--format", "json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := map[string]any{
		"pod": "any", "runtime": "devcontainer", "enabled": true,
		"exists": true, "running": true, "image": "sha256:old",
		"configured_image": "sha256:new", "outdated": true,
		"endpoint": "/tmp/x/hsd.sock", "registry": true,
		"secrets_declared": float64(1), // one env, two puts of the same key
	}
	for k, v := range want {
		if doc[k] != v {
			t.Errorf("%s = %v, want %v\n%s", k, doc[k], v, out)
		}
	}
	// an unknown comparison is null, never a guess
	e.sup.status = runtime.SupervisorStatus{}
	out = e.mustRun(t, "supervisor", "status", "any", "--format", "json")
	doc = nil
	_ = json.Unmarshal([]byte(out), &doc)
	if v, ok := doc["outdated"]; !ok || v != nil {
		t.Errorf("outdated = %v (present=%v), want null", v, ok)
	}
	if doc["running"] != false || doc["enabled"] != true {
		t.Errorf("stopped doc: %s", out)
	}
}

func TestSupervisorStatusHuman(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "any", "--provider", "mock")
	no := false
	e.sup.status = runtime.SupervisorStatus{Exists: true, Running: true,
		Image: "sha256:a", ConfiguredImage: "sha256:a", Outdated: &no,
		Endpoint: "/tmp/x/hsd.sock", Registry: true}
	out := strings.ToLower(e.mustRun(t, "supervisor", "status", "any", "--format", "table"))
	for _, w := range []string{"running", "yes", "outdated", "no", "/tmp/x/hsd.sock"} {
		if !strings.Contains(out, w) {
			t.Errorf("human status lacks %q:\n%s", w, out)
		}
	}
	if len(e.sup.calls) != 1 || e.sup.calls[0] != "status any" {
		t.Errorf("calls = %v", e.sup.calls)
	}
}

// --- C: pod show ---

func TestShowIncludesSupervisorWhenEnabled(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	yes := true
	e.sup.status = runtime.SupervisorStatus{Exists: true, Running: true, Outdated: &yes,
		Image: "sha256:a", ConfiguredImage: "sha256:b"}
	out := e.mustRun(t, "show", "on", "--format", "json")
	var doc struct {
		Supervisor map[string]any `json:"supervisor"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.Supervisor == nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if doc.Supervisor["enabled"] != true || doc.Supervisor["running"] != true || doc.Supervisor["outdated"] != true {
		t.Errorf("supervisor = %v", doc.Supervisor)
	}
	tbl := e.mustRun(t, "show", "on", "--format", "table")
	if !strings.Contains(tbl, "supervisor:") || !strings.Contains(tbl, "outdated") {
		t.Errorf("table:\n%s", tbl)
	}
}

func TestShowSupervisorUnreachableStillShowsPod(t *testing.T) {
	e := newSupCLI(t)
	e.mustRun(t, "create", "on", "--provider", "mock", "--supervisor")
	e.hErr = errors.New("no route")
	out := e.mustRun(t, "show", "on", "--format", "json")
	if !strings.Contains(out, `"enabled": true`) && !strings.Contains(out, `"enabled":true`) {
		t.Errorf("enabled flag lost:\n%s", out)
	}
	if !strings.Contains(out, "no route") {
		t.Errorf("reason not reported:\n%s", out)
	}
}

// --- surface ---

func TestSupervisorCapabilities(t *testing.T) {
	app := testApp(t)
	var buf bytes.Buffer
	app.Root.Cmd.SetOut(&buf)
	app.Root.Cmd.SetArgs([]string{"capabilities", "--format", "json"})
	if err := app.Root.Cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Leaves []struct {
			Path       string `json:"path"`
			SideEffect string `json:"side_effect"`
			Idempotent string `json:"idempotent"`
			DryRun     bool   `json:"dry_run_supported"`
		} `json:"leaves"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		se string
		dr bool
	}{
		"pod supervisor up":     {"write", true},
		"pod supervisor down":   {"destructive", true},
		"pod supervisor status": {"read", false},
	}
	seen := 0
	for _, l := range doc.Leaves {
		w, ok := want[l.Path]
		if !ok {
			continue
		}
		seen++
		if l.SideEffect != w.se || l.Idempotent != "yes" || l.DryRun != w.dr {
			t.Errorf("%s = %+v, want %s idempotent yes dry-run %v", l.Path, l, w.se, w.dr)
		}
	}
	if seen != len(want) {
		t.Errorf("capabilities lists %d of %d supervisor leaves:\n%s", seen, len(want), buf.String())
	}
}

func TestSupervisorGroupRejectsUnknownSubcommand(t *testing.T) {
	e := newSupCLI(t)
	_, err := run(t, e.app, "supervisor", "restart")
	if err == nil || exitCode(err) != 2 {
		t.Errorf("err = %v exit %d", err, exitCode(err))
	}
	e.untouched(t, "unknown subcommand")
}

func kitQuery() kitdomain.Query { return kitdomain.Query{} }
