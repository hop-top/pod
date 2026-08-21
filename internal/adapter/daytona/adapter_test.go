package daytona

import (
	"context"
	"fmt"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// fakeRunner records calls and returns canned responses.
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
	_ context.Context,
	name string,
	args ...string,
) (string, string, error) {
	call := append([]string{name}, args...)
	f.calls = append(f.calls, call)

	if f.idx < len(f.results) {
		r := f.results[f.idx]
		f.idx++
		return r.stdout, r.stderr, r.err
	}
	return f.stdout, f.stderr, f.err
}

func TestProvider(t *testing.T) {
	a := New()
	if a.Provider() != poddomain.ProviderDaytona {
		t.Fatalf(
			"got %v, want %v",
			a.Provider(), poddomain.ProviderDaytona,
		)
	}
}

func TestCreate_Success(t *testing.T) {
	fr := &fakeRunner{stdout: "ws-123\n"}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Name: "test-ws",
		Overrides: map[string]any{
			"daytona.template": "ubuntu",
			"daytona.target":   "us-east",
		},
		GPUs: poddomain.GPUSpec{
			Type: "A100", Count: 2,
		},
		EnvVars: map[string]string{
			"FOO": "bar",
		},
	}

	pod, conn, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.ID != "ws-123" {
		t.Errorf("got ID %q, want %q", pod.ID, "ws-123")
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf(
			"got status %v, want %v",
			pod.Status, poddomain.StatusRunning,
		)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
	if conn.SSHConfig() == nil {
		t.Error("expected non-nil SSHConfig")
	}

	// Verify CLI args.
	if len(fr.calls) != 1 {
		t.Fatalf(
			"expected 1 call, got %d", len(fr.calls),
		)
	}
	args := fr.calls[0]
	assertContains(t, args, "--template")
	assertContains(t, args, "ubuntu")
	assertContains(t, args, "--target")
	assertContains(t, args, "us-east")
	assertContains(t, args, "--gpu")
	assertContains(t, args, "A100:2")
}

func TestCreate_SpecNamePreserved(t *testing.T) {
	fr := &fakeRunner{stdout: "ws-456\n"}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Name: "my-workspace",
		Overrides: map[string]any{
			"daytona.template": "ubuntu",
		},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Name != "my-workspace" {
		t.Errorf(
			"got Name %q, want %q",
			pod.Name, "my-workspace",
		)
	}
	if pod.ID != "ws-456" {
		t.Errorf(
			"got ID %q, want %q", pod.ID, "ws-456",
		)
	}
}

func TestCreate_SpecNameEmpty_FallsBackToID(
	t *testing.T,
) {
	fr := &fakeRunner{stdout: "ws-789\n"}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"daytona.template": "ubuntu",
		},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Name != "ws-789" {
		t.Errorf(
			"got Name %q, want %q",
			pod.Name, "ws-789",
		)
	}
}

func TestCreate_MissingTemplate(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Overrides: map[string]any{},
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil {
		t.Fatal("expected error for missing template")
	}
}

func TestCreate_CLIError(t *testing.T) {
	fr := &fakeRunner{
		err:    fmt.Errorf("exit 1"),
		stderr: "connection refused",
	}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"daytona.template": "ubuntu",
		},
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDestroy_Success(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	err := a.Destroy(
		context.Background(),
		"ws-123",
		poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertContains(t, fr.calls[0], "delete")
	assertContains(t, fr.calls[0], "ws-123")
	assertContains(t, fr.calls[0], "--yes")
}

func TestDestroy_CLIError(t *testing.T) {
	fr := &fakeRunner{
		err:    fmt.Errorf("exit 1"),
		stderr: "not found",
	}
	a := New(WithRunner(fr))

	err := a.Destroy(
		context.Background(),
		"ws-123",
		poddomain.DestroyOpts{},
	)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStart_Success(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	conn, err := a.Start(
		context.Background(), "ws-123",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
	assertContains(t, fr.calls[0], "start")
	assertContains(t, fr.calls[0], "ws-123")
}

func TestStop_Success(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	err := a.Stop(context.Background(), "ws-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertContains(t, fr.calls[0], "stop")
	assertContains(t, fr.calls[0], "ws-123")
}

func TestConnect(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	conn, err := a.Connect(
		context.Background(), "ws-123",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("expected non-nil SSHConfig")
	}
	if cfg.Host != "ws-123" {
		t.Errorf(
			"got host %q, want %q",
			cfg.Host, "ws-123",
		)
	}
}

func TestConnector_Exec(t *testing.T) {
	fr := &fakeRunner{stdout: "hello\n"}
	a := New(WithRunner(fr))

	conn, _ := a.Connect(
		context.Background(), "ws-1",
	)
	stdout, _, err := conn.Exec(
		context.Background(), "echo hello",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stdout != "hello\n" {
		t.Errorf("got %q, want %q", stdout, "hello\n")
	}
}

func TestParseWorkspaceID(t *testing.T) {
	tests := []struct {
		name     string
		stdout   string
		fallback string
		want     string
	}{
		{
			name:   "plain text",
			stdout: "ws-abc\n",
			want:   "ws-abc",
		},
		{
			name:   "json",
			stdout: `{"id":"ws-json","name":"test"}`,
			want:   "ws-json",
		},
		{
			name:     "empty with fallback",
			stdout:   "",
			fallback: "fb",
			want:     "fb",
		},
		{
			name:   "empty no fallback",
			stdout: "",
			want:   "daytona-workspace",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseWorkspaceID(
				tt.stdout, tt.fallback,
			)
			if got != tt.want {
				t.Errorf(
					"got %q, want %q", got, tt.want,
				)
			}
		})
	}
}

func assertContains(
	t *testing.T, args []string, want string,
) {
	t.Helper()
	for _, a := range args {
		if a == want {
			return
		}
	}
	t.Errorf(
		"args %v does not contain %q", args, want,
	)
}

// TestConnectorDeclaresForwarding pins the capability the display
// stack gates on.
//
// It asserts what the adapter CLAIMS, not what it can currently do:
// `daytona workspace forward` does not exist in Daytona CLI v0.205.1,
// where the `workspace` noun was replaced by sandboxes, so this
// capability is unmet against that CLI. The assertion stays as-is
// because flipping it is a decision about whether to port the adapter
// or stop advertising forwarding, not a test fix — see the note on
// daytonaConnector.Forward.
//
// Nothing here executes a daytona binary: the runner is a fake that
// records argv, which is why this suite stayed green through the
// upstream rename.
func TestConnectorDeclaresForwarding(t *testing.T) {
	conn, err := New(WithRunner(&fakeRunner{})).
		Connect(context.Background(), "ws-123")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false; daytona forwards")
	}
}
