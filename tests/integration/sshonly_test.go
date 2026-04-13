//go:build integration

package integration

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	"hop.top/pod/internal/adapter/sshonly"
	poddomain "hop.top/pod/internal/domain"
)

// realPinger checks TCP reachability (no SSH handshake).
type realPinger struct{}

func (p *realPinger) Ping(
	_ context.Context, host string, port int,
) error {
	addr := fmt.Sprintf("%s:%d", host, port)
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return err
	}
	return conn.Close()
}

// sshAvailable checks if localhost:22 accepts TCP connections.
func sshAvailable(t *testing.T) {
	t.Helper()
	conn, err := net.DialTimeout(
		"tcp", "127.0.0.1:22", 2*time.Second,
	)
	if err != nil {
		t.Skipf("skip: localhost SSH unavailable: %v", err)
	}
	conn.Close()
}

func TestIntegration_SSHOnly_Lifecycle(t *testing.T) {
	sshAvailable(t)

	ctx := context.Background()
	sm := poddomain.NewPodStateMachine(nil)
	adapter, err := sshonly.New(sm, &realPinger{})
	if err != nil {
		t.Fatalf("sshonly.New: %v", err)
	}

	spec := poddomain.PodSpec{
		Provider: poddomain.ProviderSSH,
		Name:     "integ-ssh",
		Overrides: map[string]any{
			"ssh.host": "127.0.0.1",
			"ssh.port": 22,
			"ssh.user": "root",
		},
	}

	// Create.
	pod, conn, err := adapter.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf(
			"Status = %v, want running", pod.Status,
		)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}

	// Persist in SQLite to verify full round-trip.
	db := filepath.Join(t.TempDir(), "integ-ssh.db")
	comp, err := poddomain.Bootstrap(db, nil, adapter)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if err := comp.Service.Create(ctx, pod); err != nil {
		t.Fatalf("Service.Create: %v", err)
	}

	got, err := comp.Service.Get(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Service.Get: %v", err)
	}
	if got.Name != "integ-ssh" {
		t.Errorf("Name = %q, want integ-ssh", got.Name)
	}

	// Stop is advisory no-op for sshonly.
	if err := adapter.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Start verifies SSH reachability again.
	conn2, err := adapter.Start(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn2 == nil {
		t.Fatal("Start: expected non-nil connector")
	}

	// Connect.
	conn3, err := adapter.Connect(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn3 == nil {
		t.Fatal("Connect: nil connector")
	}

	// Destroy (no-op for sshonly, cleans adapter state).
	err = adapter.Destroy(
		ctx, pod.ID, poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}

func TestIntegration_SSHOnly_UnreachableHost(t *testing.T) {
	// This test does NOT require SSH; it checks error handling.
	ctx := context.Background()
	adapter, err := sshonly.New(nil, &realPinger{})
	if err != nil {
		t.Fatalf("sshonly.New: %v", err)
	}

	spec := poddomain.PodSpec{
		Provider: poddomain.ProviderSSH,
		Name:     "unreachable",
		Overrides: map[string]any{
			"ssh.host": "192.0.2.1", // TEST-NET-1, unreachable
			"ssh.port": 22,
		},
	}

	_, _, err = adapter.Create(ctx, spec)
	if err == nil {
		t.Fatal("expected error for unreachable host")
	}
}
