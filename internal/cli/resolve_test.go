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
	"hop.top/pod/internal/computeruse"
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

// forwardingCase is one connector shape and the verdict both
// CanTunnel spellings owe it.
type forwardingCase struct {
	name string
	conn domain.Connector
	want bool
}

// forwardingCases enumerates the shapes the rule has to separate.
//
// The two docker/e2b entries are the ones that matter: they are
// the cases where "does it forward" and "does it speak SSH" give
// opposite answers, so a table without them would pass under
// either rule and prove nothing.
func forwardingCases() []forwardingCase {
	return []forwardingCase{
		{"nil connector", nil, false},
		{
			// docker shape: forwards via socat, no SSH at all.
			name: "forwards without ssh",
			conn: &stubConnector{forwards: true},
			want: true,
		},
		{
			// e2b shape: SSH-less and Forward unimplemented.
			name: "neither forwards nor ssh",
			conn: &stubConnector{},
			want: false,
		},
		{
			// The old rule said true here. Forward is declared
			// dead, so the transport is not usable for a view
			// no matter what SSHConfig reports.
			name: "ssh but does not forward",
			conn: &stubConnector{
				ssh: &domain.SSHConfig{
					Host: "10.0.0.1", Port: 22, User: "pod",
				},
			},
			want: false,
		},
		{
			// sshonly / skypilot / daytona shape.
			name: "ssh and forwards",
			conn: &stubConnector{
				ssh: &domain.SSHConfig{
					Host: "10.0.0.1", Port: 22, User: "pod",
				},
				forwards: true,
			},
			want: true,
		},
		{
			// An adapter that never opted in stays incapable
			// even though its SSHConfig is non-nil.
			name: "never declared the capability",
			conn: &silentConnector{},
			want: false,
		},
	}
}

func TestResolvedConnector_CanTunnel(t *testing.T) {
	for _, tt := range forwardingCases() {
		t.Run(tt.name, func(t *testing.T) {
			rc := resolvedConnector{Conn: tt.conn}
			if got := rc.CanTunnel(); got != tt.want {
				t.Errorf("CanTunnel() = %v, want %v",
					got, tt.want)
			}
		})
	}
}

// TestCanTunnelDefinitionsAgree pins the two parallel spellings of
// one idea to the same answer. cli.resolvedConnector.CanTunnel
// delegates to computeruse.CanTunnel, and this fails the moment
// either grows a rule of its own.
func TestCanTunnelDefinitionsAgree(t *testing.T) {
	for _, tt := range forwardingCases() {
		t.Run(tt.name, func(t *testing.T) {
			cliSide := resolvedConnector{Conn: tt.conn}.CanTunnel()
			pkgSide := computeruse.CanTunnel(tt.conn)
			if cliSide != pkgSide {
				t.Errorf(
					"resolvedConnector.CanTunnel() = %v, "+
						"computeruse.CanTunnel() = %v",
					cliSide, pkgSide)
			}
			if cliSide != tt.want {
				t.Errorf("CanTunnel = %v, want %v",
					cliSide, tt.want)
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

// stubConnector is a Connector whose two capabilities are set
// independently, so a test can build the docker shape (forwards,
// no SSH) and the e2b shape (neither) as easily as an SSH pod.
type stubConnector struct {
	ssh      *domain.SSHConfig
	forwards bool
	// stack, when set, answers Exec. The provisioner reaches the pod
	// through the Connector, so a test that asserts on the scripts
	// the display stack sends routes them here.
	stack *fakeStackClient
}

var (
	_ domain.Connector     = (*stubConnector)(nil)
	_ domain.PortForwarder = (*stubConnector)(nil)
)

func (c *stubConnector) Exec(
	ctx context.Context, script string,
) (string, string, error) {
	if c.stack != nil {
		return c.stack.execScript(ctx, script)
	}
	return "", "", nil
}
func (c *stubConnector) Upload(context.Context, string, string) error   { return nil }
func (c *stubConnector) Download(context.Context, string, string) error { return nil }

func (c *stubConnector) Forward(context.Context, int, int) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *stubConnector) CanForward() bool { return c.forwards }

func (c *stubConnector) SSHConfig() *domain.SSHConfig { return c.ssh }

// silentConnector implements Connector but NOT PortForwarder,
// standing in for an adapter that never declared the capability.
// Its SSHConfig is non-nil so that reading it as capable would
// mean the old SSH rule had survived somewhere.
type silentConnector struct{}

var _ domain.Connector = (*silentConnector)(nil)

func (c *silentConnector) Exec(context.Context, string) (string, string, error) {
	return "", "", nil
}
func (c *silentConnector) Upload(context.Context, string, string) error   { return nil }
func (c *silentConnector) Download(context.Context, string, string) error { return nil }

func (c *silentConnector) Forward(context.Context, int, int) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *silentConnector) SSHConfig() *domain.SSHConfig {
	return &domain.SSHConfig{Host: "10.0.0.9", User: "pod"}
}

// connStubAdapter hands back one fixed connector, so a test can put
// any transport shape behind the registry lookup podSSHConfig does.
type connStubAdapter struct {
	provider domain.PodProvider
	conn     domain.Connector
}

var _ domain.Adapter = (*connStubAdapter)(nil)

func (a *connStubAdapter) Create(
	context.Context, domain.PodSpec,
) (*domain.Pod, domain.Connector, error) {
	return nil, a.conn, nil
}

func (a *connStubAdapter) Destroy(
	context.Context, string, domain.DestroyOpts,
) error {
	return nil
}

func (a *connStubAdapter) Start(
	context.Context, string,
) (domain.Connector, error) {
	return a.conn, nil
}

func (a *connStubAdapter) Stop(context.Context, string) error { return nil }

func (a *connStubAdapter) Connect(
	context.Context, string,
) (domain.Connector, error) {
	return a.conn, nil
}

func (a *connStubAdapter) Provider() domain.PodProvider { return a.provider }

// TestPodSSHConfigAsksForSSHNotForwarding keeps the terminal view
// honest.
//
// The read-only tmux attach rides SSH and nothing else, so this feeder
// must keep asking the narrow question. Since the docker adapter began
// forwarding without SSH the two questions have different answers, and
// gating here on forwarding would hand the terminal view a pod it
// cannot attach to.
func TestPodSSHConfigAsksForSSHNotForwarding(t *testing.T) {
	sshCfg := &domain.SSHConfig{Host: "10.0.0.1", Port: 22, User: "pod"}

	tests := []struct {
		name    string
		conn    domain.Connector
		wantSSH bool
	}{
		{
			// docker shape: forwards, no shell to attach over.
			name:    "forwards but has no ssh",
			conn:    &stubConnector{forwards: true},
			wantSSH: false,
		},
		{
			// sshonly shape: the terminal view's home ground.
			name:    "ssh and forwards",
			conn:    &stubConnector{ssh: sshCfg, forwards: true},
			wantSSH: true,
		},
		{
			// SSH is enough for tmux even where the GUI is not
			// on offer, so this must not be filtered out by the
			// forwarding rule.
			name:    "ssh but does not forward",
			conn:    &stubConnector{ssh: sshCfg},
			wantSSH: true,
		},
		{
			name:    "neither",
			conn:    &stubConnector{},
			wantSSH: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comp := testComponents(t)
			comp.Registry.Register(&connStubAdapter{
				provider: domain.ProviderDocker,
				conn:     tt.conn,
			})
			app := &App{Comp: comp}

			got := app.podSSHConfig(&domain.Pod{
				ID:   "pod_1",
				Name: "rig",
				Spec: domain.PodSpec{
					Provider: domain.ProviderDocker,
				},
			})
			if (got != nil) != tt.wantSSH {
				t.Errorf("podSSHConfig() = %v, want non-nil = %v",
					got, tt.wantSSH)
			}
		})
	}
}
