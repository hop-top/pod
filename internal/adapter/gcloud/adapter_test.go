package gcloud

import (
	"context"
	"errors"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// fakeRunner records calls and returns canned responses, optionally
// per call (results consumed in order, then the defaults).
type fakeRunner struct {
	calls   [][]string
	stdout  string
	stderr  string
	err     error
	results []fakeResult
	idx     int
}

type fakeResult struct {
	stdout string
	stderr string
	err    error
}

func (f *fakeRunner) Run(
	_ context.Context, name string, args ...string,
) (string, string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if f.idx < len(f.results) {
		r := f.results[f.idx]
		f.idx++
		return r.stdout, r.stderr, r.err
	}
	return f.stdout, f.stderr, f.err
}

func joined(f *fakeRunner, i int) string {
	return strings.Join(f.calls[i], " ")
}

func TestProvider(t *testing.T) {
	if got := New().Provider(); got != poddomain.ProviderGCP {
		t.Fatalf("Provider() = %v, want %v", got, poddomain.ProviderGCP)
	}
}

func TestCreate_BuildsArgs(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	spec := poddomain.PodSpec{
		Name: "my-vm",
		Disk: 50,
		Overrides: map[string]any{
			"gcp.zone":         "europe-west1-b",
			"gcp.machine_type": "e2-small",
			"gcp.image":        "projects/x/global/images/img-1",
			"gcp.project":      "proj-1",
		},
	}
	pod, _, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "my-vm" {
		t.Errorf("pod.ID = %q, want my-vm", pod.ID)
	}
	if len(r.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(r.calls))
	}
	cmd := joined(r, 0)
	for _, want := range []string{
		"gcloud compute instances create my-vm",
		"--zone europe-west1-b",
		"--machine-type e2-small",
		"--image projects/x/global/images/img-1",
		"--quiet",
		"--boot-disk-size 50GB",
		"--project proj-1",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("cmd missing %q:\n  %s", want, cmd)
		}
	}
}

func TestCreate_CustomMachineTypeFromSpec(t *testing.T) {
	r := &fakeRunner{}
	a := New(WithRunner(r))

	_, _, err := a.Create(context.Background(), poddomain.PodSpec{
		Name: "v", CPU: 4, RAM: 8,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if want := "--machine-type n1-custom-4-8192"; !strings.Contains(joined(r, 0), want) {
		t.Errorf("cmd missing %q:\n  %s", want, joined(r, 0))
	}
}

func TestCreate_Error(t *testing.T) {
	r := &fakeRunner{err: errors.New("boom"), stderr: "quota exceeded"}
	a := New(WithRunner(r))

	_, _, err := a.Create(context.Background(), poddomain.PodSpec{Name: "v"})
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "quota exceeded") {
		t.Errorf("error %q does not carry stderr", err)
	}
}

// Destroy/Start/Stop must resolve the zone first and pass --zone:
// gcloud rejects zone-less mutations ("Underspecified resource
// [vm-1]. Specify the [--zone] flag.", measured live), so the old
// single-call shape failed against real GCP for every verb.
func TestDestroy_ResolvesZoneThenDeletes(t *testing.T) {
	r := &fakeRunner{results: []fakeResult{{stdout: "us-central1-a\n"}}}
	a := New(WithRunner(r))

	if err := a.Destroy(
		context.Background(), "vm-1", poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if len(r.calls) != 2 {
		t.Fatalf("calls = %d, want 2 (zone lookup + delete)", len(r.calls))
	}
	if want := "instances list --filter name=vm-1"; !strings.Contains(joined(r, 0), want) {
		t.Errorf("lookup missing %q:\n  %s", want, joined(r, 0))
	}
	if want := "gcloud compute instances delete vm-1 --zone us-central1-a --quiet"; !strings.Contains(joined(r, 1), want) {
		t.Errorf("delete missing %q:\n  %s", want, joined(r, 1))
	}
}

func TestDestroy_UnknownInstanceErrors(t *testing.T) {
	r := &fakeRunner{results: []fakeResult{{stdout: "\n"}}}
	a := New(WithRunner(r))

	err := a.Destroy(context.Background(), "ghost", poddomain.DestroyOpts{})
	if err == nil {
		t.Fatal("Destroy of unknown instance succeeded, want error")
	}
	if len(r.calls) != 1 {
		t.Errorf("calls = %d, want 1 (lookup only, no blind delete)", len(r.calls))
	}
}

func TestStartStop_ResolveZone(t *testing.T) {
	r := &fakeRunner{results: []fakeResult{
		{stdout: "us-central1-a\n"}, {},
		{stdout: "us-central1-a\n"}, {},
	}}
	a := New(WithRunner(r))

	if _, err := a.Start(context.Background(), "vm-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := a.Stop(context.Background(), "vm-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	for i, want := range map[int]string{
		1: "gcloud compute instances start vm-1 --zone us-central1-a --quiet",
		3: "gcloud compute instances stop vm-1 --zone us-central1-a --quiet",
	} {
		if !strings.Contains(joined(r, i), want) {
			t.Errorf("call %d missing %q:\n  %s", i, want, joined(r, i))
		}
	}
}

// TestConnect_NeverNilNil pins the crash-class invariant: callers
// (cli/launch.go, cli/resolve.go) use the connector whenever err is
// nil, so every Connect outcome is a connector or an error.
func TestConnect_NeverNilNil(t *testing.T) {
	for name, r := range map[string]*fakeRunner{
		"zone lookup fails":  {err: errors.New("exit 1")},
		"instance not found": {stdout: ""},
		"no external ip":     {results: []fakeResult{{stdout: "us-central1-a\n"}, {stdout: "\n"}}},
	} {
		conn, err := New(WithRunner(r)).Connect(context.Background(), "vm-1")
		if err == nil || conn != nil {
			t.Errorf("%s: conn=%v err=%v; want nil conn + error", name, conn, err)
		}
	}
}

func TestConnect_ResolvesAddress(t *testing.T) {
	r := &fakeRunner{results: []fakeResult{
		{stdout: "us-central1-a\n"}, {stdout: "203.0.113.7\n"},
	}}
	ctx := poddomain.WithOverrides(context.Background(), map[string]any{
		"gcp.project": "proj-1", "gcp.ssh_user": "dev", "gcp.ssh_key": "/k/gce",
	})
	conn, err := New(WithRunner(r)).Connect(ctx, "vm-1")
	if err != nil || conn == nil {
		t.Fatalf("Connect: conn=%v err=%v", conn, err)
	}
	cfg := conn.SSHConfig()
	if cfg.Host != "203.0.113.7" || cfg.User != "dev" || cfg.KeyPath != "/k/gce" {
		t.Errorf("cfg = %+v", cfg)
	}
	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false")
	}
	if len(r.calls) != 2 {
		t.Fatalf("calls = %d; want zone lookup + describe", len(r.calls))
	}
	d := joined(r, 1)
	for _, w := range []string{
		"gcloud compute instances describe vm-1", "--zone us-central1-a",
		"natIP", "--project proj-1",
	} {
		if !strings.Contains(d, w) {
			t.Errorf("describe %q missing %q", d, w)
		}
	}
}

func TestConnect_DefaultKeyAndUser(t *testing.T) {
	t.Setenv("USER", "jdoe")
	t.Setenv("HOME", "/home/jdoe")
	r := &fakeRunner{results: []fakeResult{
		{stdout: "z-a\n"}, {stdout: "203.0.113.7\n"},
	}}
	conn, err := New(WithRunner(r)).Connect(context.Background(), "vm-1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.SSHConfig()
	if cfg.User != "jdoe" ||
		cfg.KeyPath != "/home/jdoe/.ssh/google_compute_engine" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestConnect_FlagLikeIDRefused(t *testing.T) {
	r := &fakeRunner{}
	if _, err := New(WithRunner(r)).Connect(context.Background(), "--evil"); err == nil {
		t.Fatal("flag-like id accepted")
	}
	if len(r.calls) != 0 {
		t.Errorf("gcloud ran: %v", r.calls)
	}
}

// requireProjectOnAllCalls asserts every recorded gcloud
// invocation (zone lookup AND mutation) carries --project.
func requireProjectOnAllCalls(
	t *testing.T, r *fakeRunner, wantCalls int, project string,
) {
	t.Helper()
	if len(r.calls) != wantCalls {
		t.Fatalf("calls = %d, want %d", len(r.calls), wantCalls)
	}
	for i := range r.calls {
		if !strings.Contains(joined(r, i), "--project "+project) {
			t.Errorf("call %d missing --project %s:\n  %s",
				i, project, joined(r, i))
		}
	}
}

// Create honors overrides["gcp.project"]; the mutation verbs used
// to drop it, silently targeting gcloud's ambient configured
// project (measured live: after switching the ambient project,
// stop could not find the instance). Callers attach the pod's
// spec overrides to ctx via poddomain.WithOverrides; every gcloud
// invocation — the zone lookup included, since the lookup itself
// is project-scoped — must carry --project when the override is
// present.
func TestMutations_ThreadProjectOverride(t *testing.T) {
	ctx := poddomain.WithOverrides(context.Background(), map[string]any{
		"gcp.project": "proj-x",
	})

	t.Run("destroy", func(t *testing.T) {
		r := &fakeRunner{results: []fakeResult{{stdout: "us-central1-a\n"}}}
		a := New(WithRunner(r))
		if err := a.Destroy(ctx, "vm-1", poddomain.DestroyOpts{}); err != nil {
			t.Fatalf("Destroy: %v", err)
		}
		requireProjectOnAllCalls(t, r, 2, "proj-x")
	})

	t.Run("start", func(t *testing.T) {
		r := &fakeRunner{results: []fakeResult{{stdout: "us-central1-a\n"}}}
		a := New(WithRunner(r))
		if _, err := a.Start(ctx, "vm-1"); err != nil {
			t.Fatalf("Start: %v", err)
		}
		requireProjectOnAllCalls(t, r, 2, "proj-x")
	})

	t.Run("stop", func(t *testing.T) {
		r := &fakeRunner{results: []fakeResult{{stdout: "us-central1-a\n"}}}
		a := New(WithRunner(r))
		if err := a.Stop(ctx, "vm-1"); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		requireProjectOnAllCalls(t, r, 2, "proj-x")
	})
}

// Without a gcp.project override the flag must stay absent —
// gcloud then falls back to its ambient configured project,
// matching Create's behavior when the spec omits the override.
func TestMutations_NoProjectFlagWithoutOverride(t *testing.T) {
	ctxs := map[string]context.Context{
		"plain ctx": context.Background(),
		"overrides without gcp.project": poddomain.WithOverrides(
			context.Background(), map[string]any{"gcp.zone": "z"}),
		"non-string gcp.project": poddomain.WithOverrides(
			context.Background(), map[string]any{"gcp.project": 7}),
	}
	for name, ctx := range ctxs {
		t.Run(name, func(t *testing.T) {
			r := &fakeRunner{results: []fakeResult{
				{stdout: "us-central1-a\n"}, {},
				{stdout: "us-central1-a\n"}, {},
				{stdout: "us-central1-a\n"}, {},
			}}
			a := New(WithRunner(r))
			if err := a.Destroy(ctx, "vm-1", poddomain.DestroyOpts{}); err != nil {
				t.Fatalf("Destroy: %v", err)
			}
			if _, err := a.Start(ctx, "vm-1"); err != nil {
				t.Fatalf("Start: %v", err)
			}
			if err := a.Stop(ctx, "vm-1"); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			for i := range r.calls {
				if strings.Contains(joined(r, i), "--project") {
					t.Errorf("call %d unexpectedly carries --project:\n  %s",
						i, joined(r, i))
				}
			}
		})
	}
}
