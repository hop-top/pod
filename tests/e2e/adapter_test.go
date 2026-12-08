//go:build e2e

package e2e

import (
	"context"
	"testing"

	poddomain "hop.top/pod/internal/domain"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/adapter/openshell"
	"hop.top/pod/internal/adapter/skypilot"
	"hop.top/pod/internal/adapter/sshonly"
)

// fakeRunner returns canned output for sky CLI commands.
type fakeRunner struct{}

func (r *fakeRunner) Run(
	_ context.Context, _ string, args ...string,
) (string, string, error) {
	if len(args) > 0 && args[0] == "launch" {
		return "Cluster fake-sky launched", "", nil
	}
	return "", "", nil
}

// fakeOpenShellRunner returns canned output for openshell CLI commands.
type fakeOpenShellRunner struct{}

func (r *fakeOpenShellRunner) Run(
	_ context.Context, _ string, args ...string,
) (string, string, error) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "sandbox" && args[i+1] == "create" {
			return `{"id":"sbx-fake-id","name":"openshell-adapt","phase":"Ready"}`, "", nil
		}
		if args[i] == "sandbox" && args[i+1] == "ssh-config" {
			return "Host openshell-openshell-adapt\n" +
				"    User sandbox\n" +
				"    ProxyCommand openshell ssh-proxy --name openshell-adapt\n", "", nil
		}
	}
	return "", "", nil
}

// fakePinger always succeeds.
type fakePinger struct{}

func (p *fakePinger) Ping(
	_ context.Context, _ string, _ int,
) error {
	return nil
}

// adapterCase defines a table-driven adapter lifecycle test.
type adapterCase struct {
	name    string
	adapter poddomain.Adapter
	spec    poddomain.PodSpec
}

func buildAdapterCases(t *testing.T) []adapterCase {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sm := poddomain.NewPodStateMachine(nil)

	mockA := mock.New(nil, sm)

	openshellA := openshell.New(openshell.WithRunner(
		&fakeOpenShellRunner{},
	))

	skyA := skypilot.New(sm, skypilot.WithRunner(
		&fakeRunner{},
	))

	sshA, err := sshonly.New(sm, &fakePinger{})
	if err != nil {
		t.Fatalf("sshonly.New: %v", err)
	}

	return []adapterCase{
		{
			name:    "mock",
			adapter: mockA,
			spec: poddomain.PodSpec{
				Provider: poddomain.ProviderMock,
				Name:     "mock-adapt",
			},
		},
		{
			name:    "skypilot-fake",
			adapter: skyA,
			spec: poddomain.PodSpec{
				Provider: poddomain.ProviderSkyPilot,
				Name:     "sky-adapt",
			},
		},
		{
			name:    "sshonly-fake",
			adapter: sshA,
			spec: poddomain.PodSpec{
				Provider: poddomain.ProviderSSH,
				Name:     "ssh-adapt",
				Overrides: map[string]any{
					"ssh.host": "127.0.0.1",
					"ssh.port": 22,
					"ssh.user": "root",
				},
			},
		},
		{
			name:    "openshell-fake",
			adapter: openshellA,
			spec: poddomain.PodSpec{
				Provider: poddomain.ProviderOpenShell,
				Name:     "openshell-adapt",
			},
		},
	}
}

func TestE2E_AdapterLifecycle(t *testing.T) {
	ctx := context.Background()

	for _, tc := range buildAdapterCases(t) {
		t.Run(tc.name, func(t *testing.T) {
			// Create.
			pod, conn, err := tc.adapter.Create(
				ctx, tc.spec,
			)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if pod == nil {
				t.Fatal("expected non-nil pod")
			}
			if conn == nil {
				t.Fatal("expected non-nil connector")
			}
			if pod.Status != poddomain.StatusRunning {
				t.Errorf(
					"Status = %v, want running",
					pod.Status,
				)
			}

			// Stop (sshonly is advisory no-op).
			if err := tc.adapter.Stop(ctx, pod.ID); err != nil {
				t.Fatalf("Stop: %v", err)
			}

			// Start.
			conn2, err := tc.adapter.Start(ctx, pod.ID)
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if conn2 == nil {
				t.Fatal("Start: expected non-nil connector")
			}

			// Connect.
			conn3, err := tc.adapter.Connect(ctx, pod.ID)
			if err != nil {
				t.Fatalf("Connect: %v", err)
			}
			if conn3 == nil {
				t.Fatal("Connect: nil connector")
			}

			// Destroy.
			err = tc.adapter.Destroy(
				ctx, pod.ID, poddomain.DestroyOpts{},
			)
			if err != nil {
				t.Fatalf("Destroy: %v", err)
			}
		})
	}
}

func TestE2E_AdapterConnectorExec(t *testing.T) {
	ctx := context.Background()

	// Only mock connector has meaningful Exec output.
	adapter := mock.New(nil, nil)
	pod, conn, err := adapter.Create(ctx, poddomain.PodSpec{
		Provider: poddomain.ProviderMock,
		Name:     "exec-test",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	_ = pod

	stdout, _, err := conn.Exec(ctx, "echo hello")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout == "" {
		t.Error("expected non-empty stdout from mock Exec")
	}
}
