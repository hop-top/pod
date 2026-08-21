package cli

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/domain"
)

// testComponents wires a temp-DB domain layer with the mock
// adapter registered, matching what the CLI suite runs against.
func testComponents(t *testing.T) *domain.Components {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "resolve.db")
	comp, err := domain.Bootstrap(dbPath, nil, mock.New(nil, nil))
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return comp
}

// seedPod creates a pod through the mock adapter so the adapter
// knows the pod ID, then persists it locally.
func seedPod(t *testing.T, comp *domain.Components, name string) *domain.Pod {
	t.Helper()
	pod := &domain.Pod{
		Spec: domain.PodSpec{
			Provider: domain.ProviderMock,
			Name:     name,
		},
	}
	if err := comp.Service.Create(context.Background(), pod); err != nil {
		t.Fatalf("seed pod %q: %v", name, err)
	}
	return pod
}

// seedOrphanPod persists a pod row directly, bypassing adapter
// dispatch, so its provider has no registered adapter.
func seedOrphanPod(
	t *testing.T,
	comp *domain.Components,
	name string,
	provider domain.PodProvider,
) *domain.Pod {
	t.Helper()
	now := time.Now().UTC()
	pod := &domain.Pod{
		ID:        "orphan-" + name,
		Name:      name,
		Spec:      domain.PodSpec{Provider: provider, Name: name},
		Status:    domain.StatusRunning,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := comp.Repo.Create(context.Background(), pod); err != nil {
		t.Fatalf("seed orphan pod %q: %v", name, err)
	}
	return pod
}

// envErr asserts err is a structured envelope and returns it.
func envErr(t *testing.T, err error) *output.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var e *output.Error
	if !errors.As(err, &e) {
		t.Fatalf("expected *output.Error, got %T: %v", err, err)
	}
	if e.SuggestedFix == "" {
		t.Errorf("envelope %q has empty SuggestedFix", e.Code)
	}
	return e
}

func TestResolveConnector_ByName(t *testing.T) {
	comp := testComponents(t)
	seedPod(t, comp, "viewer-pod")

	rc, err := resolveConnector(
		context.Background(), comp, "viewer-pod")
	if err != nil {
		t.Fatalf("resolveConnector: %v", err)
	}
	if rc.Pod == nil || rc.Pod.Name != "viewer-pod" {
		t.Fatalf("resolved wrong pod: %+v", rc.Pod)
	}
	if rc.Conn == nil {
		t.Fatal("resolveConnector returned nil connector")
	}
	// Transport is usable even though it cannot tunnel.
	out, _, err := rc.Conn.Exec(context.Background(), "echo hi")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if !strings.Contains(out, "echo hi") {
		t.Errorf("unexpected exec output: %q", out)
	}
}

func TestResolveConnector_ActivePod(t *testing.T) {
	comp := testComponents(t)
	pod := seedPod(t, comp, "active-pod")
	ctx := context.Background()
	if err := comp.Repo.SetActive(ctx, pod.ID); err != nil {
		t.Fatalf("SetActive: %v", err)
	}

	rc, err := resolveConnector(ctx, comp, "")
	if err != nil {
		t.Fatalf("resolveConnector(active): %v", err)
	}
	if rc.Pod.Name != "active-pod" {
		t.Errorf("resolved %q, want active-pod", rc.Pod.Name)
	}
}

// The mock connector reports a nil SSHConfig. resolveConnector
// must still succeed, CanTunnel must be false, and nothing may
// dereference the nil.
func TestResolveConnector_NilSSHConfigDoesNotPanic(t *testing.T) {
	comp := testComponents(t)
	seedPod(t, comp, "no-ssh-pod")

	rc, err := resolveConnector(
		context.Background(), comp, "no-ssh-pod")
	if err != nil {
		t.Fatalf("resolveConnector: %v", err)
	}
	if rc.Conn.SSHConfig() != nil {
		t.Fatal("mock connector should report nil SSHConfig")
	}
	if rc.CanTunnel() {
		t.Error("CanTunnel() = true for nil-SSHConfig connector")
	}
}

func TestResolvedConnector_CanTunnel(t *testing.T) {
	tests := []struct {
		name string
		rc   resolvedConnector
		want bool
	}{
		{"nil connector", resolvedConnector{}, false},
		{
			"nil ssh config",
			resolvedConnector{Conn: &stubConnector{}},
			false,
		},
		{
			"ssh capable",
			resolvedConnector{Conn: &stubConnector{
				ssh: &domain.SSHConfig{
					Host: "10.0.0.1", Port: 22, User: "pod",
				},
			}},
			true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rc.CanTunnel(); got != tt.want {
				t.Errorf("CanTunnel() = %v, want %v",
					got, tt.want)
			}
		})
	}
}

func TestResolveConnector_Failures(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T, comp *domain.Components) string
		wantCode string
		wantExit int
		wantMsg  string
	}{
		{
			name: "unknown pod",
			setup: func(_ *testing.T, _ *domain.Components) string {
				return "ghost-pod"
			},
			wantCode: output.CodeNotFound,
			wantExit: 3,
			wantMsg:  "ghost-pod",
		},
		{
			name: "no active pod",
			setup: func(_ *testing.T, _ *domain.Components) string {
				return ""
			},
			wantCode: output.CodeNotFound,
			wantExit: 3,
			wantMsg:  "no active pod",
		},
		{
			name: "unregistered provider",
			setup: func(t *testing.T, comp *domain.Components) string {
				seedOrphanPod(t, comp, "stray-pod",
					domain.ProviderE2B)
				return "stray-pod"
			},
			wantCode: output.CodeNotFound,
			wantExit: 3,
			wantMsg:  "stray-pod",
		},
		{
			name: "adapter does not know pod",
			setup: func(t *testing.T, comp *domain.Components) string {
				seedOrphanPod(t, comp, "phantom-pod",
					domain.ProviderMock)
				return "phantom-pod"
			},
			wantCode: output.CodeNotFound,
			wantExit: 3,
			wantMsg:  "phantom-pod",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comp := testComponents(t)
			name := tt.setup(t, comp)

			rc, err := resolveConnector(
				context.Background(), comp, name)
			e := envErr(t, err)
			if e.Code != tt.wantCode || e.ExitCode != tt.wantExit {
				t.Errorf("envelope = %s/%d, want %s/%d",
					e.Code, e.ExitCode,
					tt.wantCode, tt.wantExit)
			}
			if !strings.Contains(e.Message, tt.wantMsg) {
				t.Errorf("message %q does not echo %q",
					e.Message, tt.wantMsg)
			}
			if rc.Conn != nil {
				t.Error("failed resolve returned a connector")
			}
		})
	}
}

// stubConnector is an SSHConfig-configurable Connector used to
// exercise both sides of CanTunnel.
type stubConnector struct {
	ssh *domain.SSHConfig
}

var _ domain.Connector = (*stubConnector)(nil)

func (c *stubConnector) Exec(context.Context, string) (string, string, error) {
	return "", "", nil
}
func (c *stubConnector) Upload(context.Context, string, string) error   { return nil }
func (c *stubConnector) Download(context.Context, string, string) error { return nil }

func (c *stubConnector) Forward(context.Context, int, int) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *stubConnector) SSHConfig() *domain.SSHConfig { return c.ssh }
