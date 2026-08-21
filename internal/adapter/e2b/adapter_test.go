package e2b

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// fakeClient implements E2BClient for testing.
type fakeClient struct {
	sandboxes map[string]*SandboxInfo
	createErr error
	killErr   error
	getErr    error
	listErr   error
	execOut   string
	execErr   error
	uploadErr error
	dlData    []byte
	dlErr     error
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		sandboxes: make(map[string]*SandboxInfo),
	}
}

func (f *fakeClient) CreateSandbox(
	_ context.Context,
	template string,
	_ int,
) (*SandboxInfo, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	info := &SandboxInfo{
		ID:       "sb-123",
		Template: template,
		Status:   "running",
	}
	f.sandboxes[info.ID] = info
	return info, nil
}

func (f *fakeClient) KillSandbox(
	_ context.Context, id string,
) error {
	if f.killErr != nil {
		return f.killErr
	}
	delete(f.sandboxes, id)
	return nil
}

func (f *fakeClient) GetSandbox(
	_ context.Context, id string,
) (*SandboxInfo, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	info, ok := f.sandboxes[id]
	if !ok {
		return nil, fmt.Errorf(
			"sandbox not found: %s", id,
		)
	}
	return info, nil
}

func (f *fakeClient) ListSandboxes(
	_ context.Context,
) ([]SandboxInfo, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []SandboxInfo
	for _, s := range f.sandboxes {
		out = append(out, *s)
	}
	return out, nil
}

func (f *fakeClient) Exec(
	_ context.Context, _, _ string,
) (string, string, error) {
	return f.execOut, "", f.execErr
}

func (f *fakeClient) Upload(
	_ context.Context, _, _ string, _ []byte,
) error {
	return f.uploadErr
}

func (f *fakeClient) Download(
	_ context.Context, _, _ string,
) ([]byte, error) {
	return f.dlData, f.dlErr
}

// mustNew calls New and fails the test on error.
func mustNew(
	t *testing.T,
	client E2BClient,
	opts ...Option,
) *Adapter {
	t.Helper()
	a, err := New(client, opts...)
	if err != nil {
		t.Fatalf("New: unexpected error: %v", err)
	}
	return a
}

func TestNew_NilClient(t *testing.T) {
	_, err := New(nil)
	if err == nil {
		t.Fatal("expected error for nil client")
	}
}

func TestProvider(t *testing.T) {
	a := mustNew(t, newFakeClient())
	if a.Provider() != poddomain.ProviderE2B {
		t.Fatalf(
			"got %v, want %v",
			a.Provider(), poddomain.ProviderE2B,
		)
	}
}

func TestCreate_Success(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "python-3.11",
			"e2b.timeout":  "5m",
		},
	}

	pod, conn, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.ID != "sb-123" {
		t.Errorf(
			"got ID %q, want %q", pod.ID, "sb-123",
		)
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
		t.Error("expected nil SSHConfig for E2B")
	}
}

func TestCreate_SpecNamePreserved(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Name: "my-sandbox",
		Overrides: map[string]any{
			"e2b.template": "python-3.11",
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
	// ID should still be the provider-assigned ID.
	if pod.ID != "sb-123" {
		t.Errorf(
			"got ID %q, want %q", pod.ID, "sb-123",
		)
	}
}

func TestCreate_SpecNameEmpty_FallsBackToID(
	t *testing.T,
) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "python-3.11",
		},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Name != "sb-123" {
		t.Errorf(
			"got Name %q, want %q",
			pod.Name, "sb-123",
		)
	}
}

func TestCreate_DefaultTemplate(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc, WithTemplate("default-tpl"))

	spec := poddomain.PodSpec{
		Overrides: map[string]any{},
	}

	pod, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod.Metadata["template"] != "default-tpl" {
		t.Errorf(
			"got template %q, want %q",
			pod.Metadata["template"], "default-tpl",
		)
	}
}

func TestCreate_MissingTemplate(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{},
	}
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err == nil {
		t.Fatal("expected error for missing template")
	}
}

func TestCreate_InvalidTimeout(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "test",
			"e2b.timeout":  "not-a-duration",
		},
	}
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err == nil {
		t.Fatal("expected error for invalid timeout")
	}
}

func TestCreate_SubSecondTimeout_Ceiling(
	t *testing.T,
) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "test",
			"e2b.timeout":  "500ms",
		},
	}
	// Should succeed — 500ms rounds up to 1s.
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreate_NegativeTimeout(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(
		t, fc, WithTimeout(-1*time.Second),
	)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "test",
		},
	}
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err == nil {
		t.Fatal("expected error for negative timeout")
	}
}

func TestCreate_APIError(t *testing.T) {
	fc := newFakeClient()
	fc.createErr = fmt.Errorf("api error")
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "test",
		},
	}
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestCreate_WithTimeout(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(
		t, fc, WithTimeout(10*time.Minute),
	)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "test",
		},
	}
	_, _, err := a.Create(
		context.Background(), spec,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDestroy_Success(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	err := a.Destroy(
		context.Background(),
		"sb-123",
		poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDestroy_APIError(t *testing.T) {
	fc := newFakeClient()
	fc.killErr = fmt.Errorf("api error")
	a := mustNew(t, fc)

	err := a.Destroy(
		context.Background(),
		"sb-123",
		poddomain.DestroyOpts{},
	)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStart_NotSupported(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	conn, err := a.Start(
		context.Background(), "sb-123",
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if conn != nil {
		t.Error("expected nil connector")
	}
}

func TestStop_NoOp(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	err := a.Stop(context.Background(), "sb-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConnect(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	conn, err := a.Connect(
		context.Background(), "sb-123",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}
	if conn.SSHConfig() != nil {
		t.Error("expected nil SSHConfig")
	}
}

func TestConnector_Exec(t *testing.T) {
	fc := newFakeClient()
	fc.execOut = "hello"
	a := mustNew(t, fc)

	conn, _ := a.Connect(
		context.Background(), "sb-1",
	)
	stdout, _, err := conn.Exec(
		context.Background(), "echo hello",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stdout != "hello" {
		t.Errorf("got %q, want %q", stdout, "hello")
	}
}

func TestConnector_ExecError(t *testing.T) {
	fc := newFakeClient()
	fc.execErr = fmt.Errorf("exec failed")
	a := mustNew(t, fc)

	conn, _ := a.Connect(
		context.Background(), "sb-1",
	)
	_, _, err := conn.Exec(
		context.Background(), "bad-cmd",
	)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestConnector_Upload(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	// Create a temp file to upload.
	tmp := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(
		tmp, []byte("data"), 0o644,
	); err != nil {
		t.Fatal(err)
	}

	conn, _ := a.Connect(
		context.Background(), "sb-1",
	)
	err := conn.Upload(
		context.Background(),
		tmp, "/remote/test.txt",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestConnector_Download(t *testing.T) {
	fc := newFakeClient()
	fc.dlData = []byte("remote-data")
	a := mustNew(t, fc)

	dst := filepath.Join(t.TempDir(), "out.txt")

	conn, _ := a.Connect(
		context.Background(), "sb-1",
	)
	err := conn.Download(
		context.Background(),
		"/remote/file.txt", dst,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, _ := os.ReadFile(dst)
	if string(got) != "remote-data" {
		t.Errorf(
			"got %q, want %q",
			string(got), "remote-data",
		)
	}
}

func TestConnector_Forward_NotSupported(
	t *testing.T,
) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	conn, _ := a.Connect(
		context.Background(), "sb-1",
	)
	closer, err := conn.Forward(
		context.Background(), 8080, 80,
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if closer != nil {
		t.Error("expected nil closer")
	}
}

// TestConnectorRefusesForwarding pins e2b as incapable. Forward is
// unimplemented, so declaring the capability would promise a view
// the SDK cannot deliver.
func TestConnectorRefusesForwarding(t *testing.T) {
	a, err := New(newFakeClient())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	conn, err := a.Connect(context.Background(), "sbx-1")
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if poddomain.CanForward(conn) {
		t.Error("CanForward = true; e2b Forward is unimplemented")
	}
	if _, err := conn.Forward(context.Background(), 16080, 6080); err == nil {
		t.Error("Forward succeeded; expected the unsupported error")
	}
}
