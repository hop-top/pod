package daytona

import (
	"context"
	"fmt"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// createdOutput mirrors the real stdout of `daytona create` on CLI
// v0.205.1, captured live (leading padding and connect hints
// included, because that is what the parser has to chew through).
func createdOutput(name string) string {
	return fmt.Sprintf(
		"\n Sandbox '%s' created successfully\n\n"+
			" Connect via SSH:         daytona ssh %s\n"+
			" Open the Web Terminal:   https://22222-b1b507f9."+
			"daytonaproxy01.net\n",
		name, name,
	)
}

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
	fr := &fakeRunner{stdout: createdOutput("test-ws")}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Name: "test-ws",
		Overrides: map[string]any{
			"daytona.snapshot": "ubuntu",
			"daytona.target":   "us",
		},
		GPUs: poddomain.GPUSpec{Count: 2},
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
	if pod.ID != "test-ws" {
		t.Errorf("got ID %q, want %q", pod.ID, "test-ws")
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
	if conn.SSHConfig() != nil {
		t.Error("expected nil SSHConfig: daytona has no SSH transport pod can use")
	}

	// Verify CLI args.
	if len(fr.calls) != 1 {
		t.Fatalf(
			"expected 1 call, got %d", len(fr.calls),
		)
	}
	args := fr.calls[0]
	assertVerb(t, args, "create")
	assertContains(t, args, "--name")
	assertContains(t, args, "test-ws")
	assertContains(t, args, "--snapshot")
	assertContains(t, args, "ubuntu")
	assertContains(t, args, "--target")
	assertContains(t, args, "us")
	assertContains(t, args, "--gpu")
	assertContains(t, args, "2")
	assertContains(t, args, "--env")
	assertContains(t, args, "FOO=bar")
	// Retired argv the real CLI rejects as fatal errors.
	assertNotContains(t, args, "workspace")
	assertNotContains(t, args, "--yes")
	assertNotContains(t, args, "--template")
}

// TestCreate_GPUTypeRejected pins the honest refusal: the sandbox
// CLI's --gpu takes a unit count only, so a requested GPU model
// cannot be honored and must not be silently dropped.
func TestCreate_GPUTypeRejected(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		GPUs: poddomain.GPUSpec{
			Type: "A100", Count: 2,
		},
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil {
		t.Fatal("expected error for GPU type request")
	}
	if len(fr.calls) != 0 {
		t.Errorf(
			"CLI invoked despite refusal: %v", fr.calls,
		)
	}
}

func TestCreate_SpecNamePreserved(t *testing.T) {
	fr := &fakeRunner{
		stdout: createdOutput("my-sandbox"),
	}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Name: "my-sandbox",
		Overrides: map[string]any{
			"daytona.snapshot": "ubuntu",
		},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Name != "my-sandbox" {
		t.Errorf(
			"got Name %q, want %q",
			pod.Name, "my-sandbox",
		)
	}
	if pod.ID != "my-sandbox" {
		t.Errorf(
			"got ID %q, want %q", pod.ID, "my-sandbox",
		)
	}
}

// TestCreate_SpecNameEmpty_UsesCLIName covers the unnamed path:
// daytona generates a name and the confirmation line is the only
// place it appears, so the pod adopts it.
func TestCreate_SpecNameEmpty_UsesCLIName(
	t *testing.T,
) {
	fr := &fakeRunner{
		stdout: createdOutput("generated-name"),
	}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"daytona.snapshot": "ubuntu",
		},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Name != "generated-name" {
		t.Errorf(
			"got Name %q, want %q",
			pod.Name, "generated-name",
		)
	}
	if pod.ID != "generated-name" {
		t.Errorf(
			"got ID %q, want %q",
			pod.ID, "generated-name",
		)
	}
}

// TestCreate_NoSnapshot verifies snapshot is optional: the CLI
// falls back to the account default, so the flag must be absent
// rather than sent empty.
func TestCreate_NoSnapshot(t *testing.T) {
	fr := &fakeRunner{stdout: createdOutput("bare")}
	a := New(WithRunner(fr))

	spec := poddomain.PodSpec{Name: "bare"}
	_, _, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertNotContains(t, fr.calls[0], "--snapshot")
}

// TestCreate_UnparseableOutput pins the refusal to invent a
// handle: a sandbox we cannot name cannot be exec'd or deleted.
func TestCreate_UnparseableOutput(t *testing.T) {
	fr := &fakeRunner{stdout: "something unexpected\n"}
	a := New(WithRunner(fr))

	_, _, err := a.Create(
		context.Background(), poddomain.PodSpec{},
	)
	if err == nil {
		t.Fatal("expected error for unparseable output")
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
			"daytona.snapshot": "ubuntu",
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
	assertVerb(t, fr.calls[0], "delete")
	assertContains(t, fr.calls[0], "ws-123")
	// --yes does not exist on `daytona delete`; sending it is a
	// fatal unknown-flag error on the real CLI.
	assertNotContains(t, fr.calls[0], "--yes")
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
	assertVerb(t, fr.calls[0], "start")
	assertContains(t, fr.calls[0], "ws-123")
}

func TestStop_Success(t *testing.T) {
	fr := &fakeRunner{}
	a := New(WithRunner(fr))

	err := a.Stop(context.Background(), "ws-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertVerb(t, fr.calls[0], "stop")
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
	if cfg := conn.SSHConfig(); cfg != nil {
		t.Fatalf("SSHConfig = %+v; want nil (no usable ssh transport)", cfg)
	}
	if poddomain.CanForward(conn) {
		t.Error("CanForward = true; daytona ssh rejects tunnel flags")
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
	// `daytona exec [SANDBOX] -- [COMMAND]`.
	assertVerb(t, fr.calls[0], "exec")
	assertContains(t, fr.calls[0], "ws-1")
	assertContains(t, fr.calls[0], "--")
	assertContains(t, fr.calls[0], "echo hello")
	assertNotContains(t, fr.calls[0], "workspace")
}

// TestConnector_UploadDownloadUnsupported pins the honest gap:
// the sandbox CLI ships no file-transfer verb (`workspace cp` had
// no successor), so both directions fail loudly instead of
// shelling out to a command that does not exist.
func TestConnector_UploadDownloadUnsupported(
	t *testing.T,
) {
	fr := &fakeRunner{}
	conn, err := New(WithRunner(fr)).Connect(
		context.Background(), "ws-1",
	)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if err := conn.Upload(
		context.Background(), "/l", "/r",
	); err == nil {
		t.Error("Upload succeeded; expected unsupported error")
	}
	if err := conn.Download(
		context.Background(), "/r", "/l",
	); err == nil {
		t.Error("Download succeeded; expected unsupported error")
	}
	if len(fr.calls) != 0 {
		t.Errorf(
			"CLI invoked for unsupported transfer: %v",
			fr.calls,
		)
	}
}

func TestParseSandboxName(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		want   string
	}{
		{
			name:   "real create output",
			stdout: createdOutput("pod-port-probe"),
			want:   "pod-port-probe",
		},
		{
			name: "confirmation line alone",
			stdout: " Sandbox 'ws-abc' created " +
				"successfully\n",
			want: "ws-abc",
		},
		{
			name:   "empty",
			stdout: "",
			want:   "",
		},
		{
			name:   "unrelated output",
			stdout: "Deprecated flag ignored\n",
			want:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSandboxName(tt.stdout)
			if got != tt.want {
				t.Errorf(
					"got %q, want %q", got, tt.want,
				)
			}
		})
	}
}

// assertVerb pins the CLI verb by position: argv[0] is the binary,
// argv[1] must be the subcommand. A positional check (rather than
// contains) is what catches a stray noun like `workspace` being
// prepended again.
func assertVerb(
	t *testing.T, args []string, verb string,
) {
	t.Helper()
	if len(args) < 2 || args[1] != verb {
		t.Errorf(
			"argv %v: want %q as the subcommand", args, verb,
		)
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

func assertNotContains(
	t *testing.T, args []string, banned string,
) {
	t.Helper()
	for _, a := range args {
		if a == banned {
			t.Errorf(
				"args %v contains banned token %q",
				args, banned,
			)
		}
	}
}

// TestConnectorRefusesForwarding pins the capability the display
// stack gates on.
//
// The sandbox-centric daytona CLI (v0.205.1, probed live) has no
// forward verb: `ssh` accepts exactly one argument and rejects
// tunnel flags, and `preview-url` mints a signed PUBLIC url rather
// than a loopback bind. Forward therefore errors and CanForward
// answers false, so viewers are steered to terminal mode instead
// of a tunnel that could never open.
func TestConnectorRefusesForwarding(t *testing.T) {
	fr := &fakeRunner{}
	conn, err := New(WithRunner(fr)).
		Connect(context.Background(), "ws-123")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if poddomain.CanForward(conn) {
		t.Error("CanForward = true; daytona cannot forward")
	}
	_, err = conn.Forward(
		context.Background(), 16080, 6080,
	)
	if err == nil {
		t.Error("Forward succeeded; expected unsupported error")
	}
	if !strings.Contains(err.Error(), "not supported") {
		t.Errorf(
			"Forward error should say unsupported, got: %v",
			err,
		)
	}
	if len(fr.calls) != 0 {
		t.Errorf(
			"CLI invoked for unsupported forward: %v",
			fr.calls,
		)
	}
}
