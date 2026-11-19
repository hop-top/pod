package runloop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// fakeClient scripts RunloopClient responses and records calls.
type fakeClient struct {
	calls []string

	createParams CreateParams
	createDevbox *Devbox
	createErr    error

	// waitResults are consumed one per WaitForStatus call; a nil
	// entry yields ErrWaitTimeout.
	waitResults []*Devbox
	waitErr     error

	// execWaits are consumed one per WaitForExecution call; a
	// nil entry yields ErrWaitTimeout. Empty list means every
	// call answers completed with exit 0.
	execWaits   []*ExecResult
	execWaitErr error
	execErr     error

	uploaded    map[string][]byte
	downloadRes []byte
	downloadErr error

	sshKey    *SSHKey
	sshKeyErr error

	suspendErr  error
	resumeErr   error
	shutdownErr error
}

func (f *fakeClient) record(call string) {
	f.calls = append(f.calls, call)
}

func (f *fakeClient) CreateDevbox(
	_ context.Context, params CreateParams,
) (*Devbox, error) {
	f.record("create")
	f.createParams = params
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.createDevbox != nil {
		return f.createDevbox, nil
	}
	return &Devbox{
		ID: "dbx_1", Status: "provisioning",
	}, nil
}

func (f *fakeClient) GetDevbox(
	_ context.Context, id string,
) (*Devbox, error) {
	f.record("get " + id)
	return &Devbox{ID: id, Status: StatusRunning}, nil
}

func (f *fakeClient) WaitForStatus(
	_ context.Context,
	id string,
	_ []string,
	_ int,
) (*Devbox, error) {
	f.record("wait " + id)
	if f.waitErr != nil {
		return nil, f.waitErr
	}
	if len(f.waitResults) == 0 {
		return &Devbox{
			ID: id, Status: StatusRunning,
		}, nil
	}
	next := f.waitResults[0]
	f.waitResults = f.waitResults[1:]
	if next == nil {
		return nil, ErrWaitTimeout
	}
	return next, nil
}

func (f *fakeClient) SuspendDevbox(
	_ context.Context, id string,
) (*Devbox, error) {
	f.record("suspend " + id)
	if f.suspendErr != nil {
		return nil, f.suspendErr
	}
	return &Devbox{ID: id, Status: "suspending"}, nil
}

func (f *fakeClient) ResumeDevbox(
	_ context.Context, id string,
) (*Devbox, error) {
	f.record("resume " + id)
	if f.resumeErr != nil {
		return nil, f.resumeErr
	}
	return &Devbox{ID: id, Status: "resuming"}, nil
}

func (f *fakeClient) ShutdownDevbox(
	_ context.Context, id string,
) (*Devbox, error) {
	f.record("shutdown " + id)
	if f.shutdownErr != nil {
		return nil, f.shutdownErr
	}
	return &Devbox{ID: id, Status: StatusShutdown}, nil
}

func (f *fakeClient) KeepAlive(
	_ context.Context, id string,
) error {
	f.record("keep_alive " + id)
	return nil
}

func (f *fakeClient) ExecuteAsync(
	_ context.Context, id, cmd string,
) (*ExecResult, error) {
	f.record("exec_async " + id + " " + cmd)
	if f.execErr != nil {
		return nil, f.execErr
	}
	return &ExecResult{
		DevboxID:    id,
		ExecutionID: "exec-1",
		Status:      ExecQueued,
	}, nil
}

func (f *fakeClient) GetExecution(
	_ context.Context, id, executionID string,
) (*ExecResult, error) {
	f.record("exec_get " + id + " " + executionID)
	zero := 0
	return &ExecResult{
		DevboxID:    id,
		ExecutionID: executionID,
		Status:      ExecCompleted,
		ExitStatus:  &zero,
	}, nil
}

func (f *fakeClient) WaitForExecution(
	_ context.Context,
	id, executionID string,
	_ []string,
	_ int,
) (*ExecResult, error) {
	f.record("exec_wait " + id + " " + executionID)
	if f.execWaitErr != nil {
		return nil, f.execWaitErr
	}
	if len(f.execWaits) == 0 {
		zero := 0
		return &ExecResult{
			DevboxID:    id,
			ExecutionID: executionID,
			Status:      ExecCompleted,
			ExitStatus:  &zero,
		}, nil
	}
	next := f.execWaits[0]
	f.execWaits = f.execWaits[1:]
	if next == nil {
		return nil, ErrWaitTimeout
	}
	return next, nil
}

func (f *fakeClient) UploadFile(
	_ context.Context, id, path string, data []byte,
) error {
	f.record("upload " + id + " " + path)
	if f.uploaded == nil {
		f.uploaded = make(map[string][]byte)
	}
	f.uploaded[path] = data
	return nil
}

func (f *fakeClient) DownloadFile(
	_ context.Context, id, path string,
) ([]byte, error) {
	f.record("download " + id + " " + path)
	if f.downloadErr != nil {
		return nil, f.downloadErr
	}
	return f.downloadRes, nil
}

func (f *fakeClient) CreateSSHKey(
	_ context.Context, id string,
) (*SSHKey, error) {
	f.record("create_ssh_key " + id)
	if f.sshKeyErr != nil {
		return nil, f.sshKeyErr
	}
	if f.sshKey != nil {
		return f.sshKey, nil
	}
	return &SSHKey{
		URL:        id + ".ssh.runloop.ai",
		User:       "user",
		PrivateKey: "-----BEGIN EC PRIVATE KEY-----\nfake\n-----END EC PRIVATE KEY-----\n",
	}, nil
}

// newTestAdapter builds an adapter over a fake client with SSH
// keys landing in a test-owned directory.
func newTestAdapter(
	t *testing.T, f *fakeClient, opts ...Option,
) *Adapter {
	t.Helper()
	opts = append(
		[]Option{WithSSHKeyDir(t.TempDir())}, opts...,
	)
	a, err := New(f, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

func TestNewRejectsNilClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("expected error for nil client")
	}
}

func TestNewSkipsNilOptions(t *testing.T) {
	a, err := New(&fakeClient{}, nil)
	if err != nil {
		t.Fatalf("New(client, nil): %v", err)
	}
	if got := a.Provider(); got != poddomain.ProviderRunloop {
		t.Fatalf("Provider() = %v", got)
	}
}

// TestProviderNameRoundTrip pins the provider registration this
// adapter added to the domain enum: the string form is "runloop"
// and it parses back.
func TestProviderNameRoundTrip(t *testing.T) {
	if got := poddomain.ProviderRunloop.String(); got != "runloop" {
		t.Fatalf("String() = %q, want %q", got, "runloop")
	}
	p, err := poddomain.ParsePodProvider("runloop")
	if err != nil {
		t.Fatalf("ParsePodProvider: %v", err)
	}
	if p != poddomain.ProviderRunloop {
		t.Fatalf("parsed = %v", p)
	}
}

func TestCreateHappyPath(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)

	spec := poddomain.PodSpec{
		Name:    "worker",
		EnvVars: map[string]string{"K": "v"},
		Overrides: map[string]any{
			"runloop.blueprint":     "bp",
			"runloop.keep_alive":    "30m",
			"runloop.resource_size": "MEDIUM",
		},
	}
	pod, conn, err := a.Create(t.Context(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if f.createParams.Name != "worker" ||
		f.createParams.Environment["K"] != "v" ||
		f.createParams.BlueprintName != "bp" ||
		f.createParams.KeepAliveSeconds != 1800 ||
		f.createParams.ResourceSize != "MEDIUM" {
		t.Errorf("params = %+v", f.createParams)
	}

	if pod.ID != "dbx_1" || pod.Name != "worker" ||
		pod.Status != poddomain.StatusRunning ||
		!pod.Active {
		t.Errorf("pod = %+v", pod)
	}
	if pod.Metadata["devbox"] != "dbx_1" ||
		pod.Metadata["blueprint"] != "bp" {
		t.Errorf("metadata = %+v", pod.Metadata)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
}

// TestCreateDefaultsOmitLifetime pins TTL threading: with no
// option and no override, keep_alive_time_seconds is zero (the
// client omits it and Runloop's 1h server default applies); the
// WithKeepAlive option sets it; the override wins over both.
func TestCreateDefaultsOmitLifetime(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	if _, _, err := a.Create(
		t.Context(), poddomain.PodSpec{},
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if f.createParams.KeepAliveSeconds != 0 {
		t.Errorf("keep_alive = %d, want 0 (omitted)",
			f.createParams.KeepAliveSeconds)
	}

	f2 := &fakeClient{}
	a2 := newTestAdapter(t, f2, WithKeepAlive(2*time.Hour))
	if _, _, err := a2.Create(
		t.Context(), poddomain.PodSpec{},
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if f2.createParams.KeepAliveSeconds != 7200 {
		t.Errorf("keep_alive = %d, want 7200",
			f2.createParams.KeepAliveSeconds)
	}

	f3 := &fakeClient{}
	a3 := newTestAdapter(t, f3, WithKeepAlive(2*time.Hour))
	if _, _, err := a3.Create(t.Context(), poddomain.PodSpec{
		Overrides: map[string]any{
			"runloop.keep_alive": "15m",
		},
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if f3.createParams.KeepAliveSeconds != 900 {
		t.Errorf("keep_alive = %d, want 900 (override wins)",
			f3.createParams.KeepAliveSeconds)
	}
}

func TestCreateRejectsBadOverrides(t *testing.T) {
	for name, overrides := range map[string]map[string]any{
		"bad duration": {
			"runloop.keep_alive": "soon",
		},
		"negative duration": {
			"runloop.keep_alive": "-5m",
		},
		"beyond 48h": {
			"runloop.keep_alive": "49h",
		},
		"unknown size": {
			"runloop.resource_size": "GIGANTIC",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeClient{}
			a := newTestAdapter(t, f)
			_, _, err := a.Create(
				t.Context(),
				poddomain.PodSpec{Overrides: overrides},
			)
			if err == nil {
				t.Fatal("expected error")
			}
			if len(f.calls) != 0 {
				t.Errorf(
					"invalid spec reached the API: %v",
					f.calls,
				)
			}
		})
	}
}

// TestCreatePollsThroughWaitTimeouts pins the long-poll loop: a
// 408 slice is "not yet", not failure.
func TestCreatePollsThroughWaitTimeouts(t *testing.T) {
	f := &fakeClient{
		waitResults: []*Devbox{
			nil, // 408
			nil, // 408
			{ID: "dbx_1", Status: StatusRunning},
		},
	}
	a := newTestAdapter(t, f)

	if _, _, err := a.Create(
		t.Context(), poddomain.PodSpec{},
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	waits := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "wait ") {
			waits++
		}
	}
	if waits != 3 {
		t.Errorf("wait calls = %d, want 3", waits)
	}
}

// TestCreateFailedBootShutsDevboxDown pins the orphan guard: when
// the devbox reaches failure instead of running, Create errors
// AND tears the devbox down so a failed create is not billed for
// its remaining lifetime.
func TestCreateFailedBootShutsDevboxDown(t *testing.T) {
	f := &fakeClient{
		waitResults: []*Devbox{{
			ID:            "dbx_1",
			Status:        StatusFailure,
			FailureReason: "oom",
		}},
	}
	a := newTestAdapter(t, f)

	_, _, err := a.Create(t.Context(), poddomain.PodSpec{})
	if err == nil || !strings.Contains(err.Error(), "oom") {
		t.Fatalf("err = %v, want failure reason", err)
	}
	found := false
	for _, c := range f.calls {
		if c == "shutdown dbx_1" {
			found = true
		}
	}
	if !found {
		t.Errorf(
			"failed boot left devbox alive: %v", f.calls,
		)
	}
}

// TestCreateBootTimeoutGivesUpAndCleansUp pins the adapter-side
// deadline: endless 408s stop at the boot timeout, with the same
// orphan guard.
func TestCreateBootTimeoutGivesUpAndCleansUp(
	t *testing.T,
) {
	f := &fakeClient{
		waitErr: ErrWaitTimeout,
	}
	a := newTestAdapter(t, f, WithBootTimeout(0))

	_, _, err := a.Create(t.Context(), poddomain.PodSpec{})
	if err == nil ||
		!strings.Contains(err.Error(), "not running") {
		t.Fatalf("err = %v, want boot timeout", err)
	}
	found := false
	for _, c := range f.calls {
		if c == "shutdown dbx_1" {
			found = true
		}
	}
	if !found {
		t.Errorf("timeout left devbox alive: %v", f.calls)
	}
}

func TestDestroyShutsDown(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	if err := a.Destroy(
		t.Context(), "dbx_1", poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if len(f.calls) != 1 || f.calls[0] != "shutdown dbx_1" {
		t.Errorf("calls = %v", f.calls)
	}
}

// TestDestroyToleratesAlreadyTerminal pins idempotency: the API
// answers 409 when the devbox already failed or shut down, which
// is the state Destroy exists to guarantee.
func TestDestroyToleratesAlreadyTerminal(t *testing.T) {
	f := &fakeClient{
		shutdownErr: &APIError{
			Method:     http.MethodPost,
			Path:       "/v1/devboxes/dbx_1/shutdown",
			StatusCode: http.StatusConflict,
			Body:       "already shutdown",
		},
	}
	a := newTestAdapter(t, f)
	if err := a.Destroy(
		t.Context(), "dbx_1", poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy on terminal devbox: %v", err)
	}
}

func TestDestroyPropagatesOtherErrors(t *testing.T) {
	f := &fakeClient{
		shutdownErr: &APIError{
			StatusCode: http.StatusNotFound,
			Body:       "no such devbox",
		},
	}
	a := newTestAdapter(t, f)
	if err := a.Destroy(
		t.Context(), "dbx_1", poddomain.DestroyOpts{},
	); err == nil {
		t.Fatal("expected error for 404")
	}
}

func TestStopSuspends(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	if err := a.Stop(t.Context(), "dbx_1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(f.calls) != 1 || f.calls[0] != "suspend dbx_1" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestStartResumesAndWaits(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, err := a.Start(t.Context(), "dbx_1")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn == nil {
		t.Fatal("expected connector")
	}
	if f.calls[0] != "resume dbx_1" ||
		f.calls[1] != "wait dbx_1" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestStartPropagatesResumeError(t *testing.T) {
	f := &fakeClient{
		resumeErr: fmt.Errorf("nope"),
	}
	a := newTestAdapter(t, f)
	if _, err := a.Start(t.Context(), "dbx_1"); err == nil {
		t.Fatal("expected error")
	}
}

func TestConnectorExec(t *testing.T) {
	zero := 0
	f := &fakeClient{
		execWaits: []*ExecResult{{
			Status:     ExecCompleted,
			Stdout:     "out",
			Stderr:     "warn",
			ExitStatus: &zero,
		}},
	}
	a := newTestAdapter(t, f)
	conn, err := a.Connect(t.Context(), "dbx_1")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	stdout, stderr, err := conn.Exec(t.Context(), "ls")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "out" || stderr != "warn" {
		t.Errorf("exec = %q / %q", stdout, stderr)
	}
	// The migration invariant: commands ride execute_async +
	// executions polling; nothing may touch the deprecated sync
	// endpoint.
	sawStart := false
	for _, call := range f.calls {
		if call == "exec_async dbx_1 ls" {
			sawStart = true
		}
	}
	if !sawStart {
		t.Errorf("Exec never started async: %v", f.calls)
	}
}

// TestConnectorExecPollsThroughWaitTimeouts pins the executions
// poll loop: 408 slices are "not yet", and the command's output
// arrives after them.
func TestConnectorExecPollsThroughWaitTimeouts(
	t *testing.T,
) {
	zero := 0
	f := &fakeClient{
		execWaits: []*ExecResult{
			nil, // 408
			nil, // 408
			{
				Status:     ExecCompleted,
				Stdout:     "late",
				ExitStatus: &zero,
			},
		},
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")
	stdout, _, err := conn.Exec(t.Context(), "slow")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "late" {
		t.Errorf("stdout = %q", stdout)
	}
	waits := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, "exec_wait ") {
			waits++
		}
	}
	if waits != 3 {
		t.Errorf("wait calls = %d, want 3", waits)
	}
}

// TestConnectorExecTimesOutOnDaemonClass pins the backstop for
// the measured daemon-start behavior: an execution that never
// completes (endless 408s) surfaces as a timeout error naming
// the cause, not a hang.
func TestConnectorExecTimesOutOnDaemonClass(t *testing.T) {
	f := &fakeClient{execWaitErr: ErrWaitTimeout}
	a := newTestAdapter(t, f, WithExecTimeout(0))
	conn, _ := a.Connect(t.Context(), "dbx_1")
	_, _, err := conn.Exec(t.Context(), "nohup serve &")
	if err == nil || !strings.Contains(
		err.Error(), "background",
	) {
		t.Fatalf("err = %v, want daemon-class timeout", err)
	}
}

// TestConnectorExecNilExitRejected pins the pointer honesty: a
// "completed" execution without exit_status must not read as
// exit 0.
func TestConnectorExecNilExitRejected(t *testing.T) {
	f := &fakeClient{
		execWaits: []*ExecResult{{
			Status: ExecCompleted,
			Stdout: "out",
		}},
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")
	_, _, err := conn.Exec(t.Context(), "ls")
	if err == nil || !strings.Contains(
		err.Error(), "without exit status",
	) {
		t.Fatalf("err = %v", err)
	}
}

// TestConnectorExecNonZeroExit pins the connector contract: a
// non-zero exit is an error naming the code, with stdout/stderr
// still returned as diagnostics.
func TestConnectorExecNonZeroExit(t *testing.T) {
	three := 3
	f := &fakeClient{
		execWaits: []*ExecResult{{
			Status:     ExecCompleted,
			Stdout:     "partial",
			Stderr:     "boom",
			ExitStatus: &three,
		}},
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")
	stdout, stderr, err := conn.Exec(t.Context(), "boom")
	if err == nil ||
		!strings.Contains(err.Error(), "exited 3") {
		t.Fatalf("err = %v, want exit code", err)
	}
	if stdout != "partial" || stderr != "boom" {
		t.Errorf("exec = %q / %q", stdout, stderr)
	}
}

func TestConnectorUploadDownload(t *testing.T) {
	f := &fakeClient{
		downloadRes: []byte("remote-content"),
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")

	dir := t.TempDir()
	local := filepath.Join(dir, "in.txt")
	if err := os.WriteFile(
		local, []byte("local-content"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := conn.Upload(
		t.Context(), local, "work/in.txt",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if string(f.uploaded["work/in.txt"]) != "local-content" {
		t.Errorf("uploaded = %q",
			f.uploaded["work/in.txt"])
	}

	out := filepath.Join(dir, "out.txt")
	if err := conn.Download(
		t.Context(), "work/out.txt", out,
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "remote-content" {
		t.Errorf("downloaded = %q", got)
	}
}

// TestConnectorForwardOpensSSHTunnel pins the Forward
// implementation, built on the 2026-08-22 live measurement that
// `ssh -L` carries traffic through the TLS ProxyCommand: the
// invocation rides the materialized ssh_config snippet, targets
// the devbox host, and — load-bearing, docker's socat lesson —
// binds the LOCAL end to 127.0.0.1 explicitly so the forwarded
// port never appears on the LAN.
func TestConnectorForwardOpensSSHTunnel(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")

	rc := conn.(*runloopConnector)
	var order []string
	var gotArgs []string
	rc.checkSSH = func(
		_ context.Context, confPath, host string,
	) error {
		order = append(order, "check "+confPath+" "+host)
		return nil
	}
	rc.startForward = func(
		_ context.Context, args []string,
	) (io.Closer, error) {
		order = append(order, "start")
		gotArgs = args
		return io.NopCloser(nil), nil
	}

	closer, err := conn.Forward(t.Context(), 8080, 80)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	// Readiness precedes the tunnel: the gateway registers fresh
	// devboxes seconds after "running" (measured), and a tunnel
	// started into that gap dies with ExitOnForwardFailure.
	if len(order) != 2 ||
		!strings.HasPrefix(order[0], "check ") ||
		order[1] != "start" {
		t.Fatalf("order = %v, want check then start", order)
	}

	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{
		"-F " + rc.sshConf,
		"-L 127.0.0.1:8080:127.0.0.1:80",
		"-o ExitOnForwardFailure=yes",
		"-N " + rc.ssh.Host,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("ssh args missing %q: %q",
				want, joined)
		}
	}
	if !poddomain.CanForward(conn) {
		t.Fatal("CanForward = false on measured transport")
	}
}

// TestConnectorForwardNeedsSSH pins the failure mode when
// credentials never materialized: a refusal, not a tunnel to
// nowhere.
func TestConnectorForwardNeedsSSH(t *testing.T) {
	f := &fakeClient{
		sshKeyErr: fmt.Errorf("key service down"),
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")
	if _, err := conn.Forward(
		t.Context(), 8080, 80,
	); err == nil {
		t.Fatal("expected Forward to refuse without SSH")
	}
}

// TestConnectorForwardReadinessFailurePropagates pins the other
// half of the readiness wait: when ssh never comes up, Forward
// errors with the handshake evidence instead of handing back a
// tunnel that is already dead.
func TestConnectorForwardReadinessFailurePropagates(
	t *testing.T,
) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")

	rc := conn.(*runloopConnector)
	rc.sshReadyTimeout = -time.Second // expire immediately
	rc.checkSSH = func(
		_ context.Context, _, _ string,
	) error {
		return fmt.Errorf("Connection closed by UNKNOWN")
	}
	started := false
	rc.startForward = func(
		_ context.Context, _ []string,
	) (io.Closer, error) {
		started = true
		return io.NopCloser(nil), nil
	}

	_, err := conn.Forward(t.Context(), 8080, 80)
	if err == nil || !strings.Contains(
		err.Error(), "not ready",
	) {
		t.Fatalf("err = %v, want readiness failure", err)
	}
	if started {
		t.Fatal("tunnel started despite failed readiness")
	}
}

func TestConnectorSSHMaterialization(t *testing.T) {
	keyDir := t.TempDir()
	f := &fakeClient{}
	a, err := New(f, WithSSHKeyDir(keyDir))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := a.Connect(t.Context(), "dbx_1")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("expected SSHConfig")
	}
	if cfg.Host != "dbx_1.ssh.runloop.ai" ||
		cfg.User != "user" || cfg.Port != 22 {
		t.Errorf("cfg = %+v", cfg)
	}

	wantProxy := "openssl s_client -quiet " +
		"-servername %h -connect ssh.runloop.ai:443"
	if cfg.ProxyCommand != wantProxy {
		t.Errorf("ProxyCommand = %q, want %q",
			cfg.ProxyCommand, wantProxy)
	}

	keyPath := filepath.Join(keyDir, "dbx_1.pem")
	if cfg.KeyPath != keyPath {
		t.Errorf("KeyPath = %q, want %q",
			cfg.KeyPath, keyPath)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("key mode = %v, want 0600", info.Mode())
	}

	conf, err := os.ReadFile(
		filepath.Join(keyDir, "dbx_1.conf"),
	)
	if err != nil {
		t.Fatalf("conf snippet: %v", err)
	}
	for _, want := range []string{
		"Host dbx_1.ssh.runloop.ai",
		"User user",
		"IdentityFile " + keyPath,
		"ProxyCommand openssl s_client -quiet " +
			"-servername %h -connect ssh.runloop.ai:443",
	} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("conf missing %q:\n%s", want, conf)
		}
	}
}

// TestConnectorSSHFailureIsNonFatal pins best-effort
// materialization: a failed key fetch yields a connector that
// still execs, with SSHConfig answering nil — the shape every
// consumer already treats as "not SSH-capable".
func TestConnectorSSHFailureIsNonFatal(t *testing.T) {
	f := &fakeClient{
		sshKeyErr: fmt.Errorf("key service down"),
	}
	a := newTestAdapter(t, f)
	conn, err := a.Connect(t.Context(), "dbx_1")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if cfg := conn.SSHConfig(); cfg != nil {
		t.Errorf("SSHConfig = %+v, want nil", cfg)
	}
	if _, _, err := conn.Exec(
		t.Context(), "true",
	); err != nil {
		t.Errorf("Exec after ssh failure: %v", err)
	}
}

// TestConnectorSSHIncompleteResponseRejected pins the guard on
// the create_ssh_key response: missing url/user/key must not
// produce a half-usable SSHConfig.
func TestConnectorSSHIncompleteResponseRejected(
	t *testing.T,
) {
	f := &fakeClient{
		sshKey: &SSHKey{URL: "", User: "user",
			PrivateKey: "k"},
	}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")
	if cfg := conn.SSHConfig(); cfg != nil {
		t.Errorf("SSHConfig = %+v, want nil", cfg)
	}
}

func TestSSHProxyCommand(t *testing.T) {
	// Live host shape: devbox-<uuid>.<org-uuid>.ssh.<domain>.
	// The gateway is ssh.<domain>:443 — from the ".ssh." marker
	// on — matching Runloop's CLI.
	got := SSHProxyCommand(
		"devbox-01a02a14.01a028ef.ssh.runloop.ai",
	)
	want := "openssl s_client -quiet -servername %h " +
		"-connect ssh.runloop.ai:443"
	if got != want {
		t.Errorf("SSHProxyCommand = %q, want %q",
			got, want)
	}

	// No derivable gateway: fall back to the default.
	got = SSHProxyCommand("localhost")
	if !strings.Contains(got, defaultSSHGateway) {
		t.Errorf("fallback = %q", got)
	}
}

// TestSSHConfigReturnsCopy pins that mutating the returned
// config cannot corrupt the connector's stored one.
func TestSSHConfigReturnsCopy(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, _ := a.Connect(t.Context(), "dbx_1")

	first := conn.SSHConfig()
	if first == nil {
		t.Fatal("expected SSHConfig")
	}
	first.Host = "tampered"
	second := conn.SSHConfig()
	if second.Host == "tampered" {
		t.Error("SSHConfig aliases internal state")
	}
}

// TestCreateWaitRealFailurePropagates pins that a non-timeout
// wait error is not retried into an infinite loop.
func TestCreateWaitRealFailurePropagates(t *testing.T) {
	f := &fakeClient{
		waitErr: errors.New("api exploded"),
	}
	a := newTestAdapter(t, f)
	_, _, err := a.Create(t.Context(), poddomain.PodSpec{})
	if err == nil ||
		!strings.Contains(err.Error(), "api exploded") {
		t.Fatalf("err = %v", err)
	}
}
