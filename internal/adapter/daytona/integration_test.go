//go:build integration

package daytona

import (
	"context"
	"os/exec"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

func TestIntegration_FullLifecycle(t *testing.T) {
	if _, err := exec.LookPath("daytona"); err != nil {
		t.Skip("daytona binary not in PATH")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Minute,
	)
	defer cancel()

	a := New()

	spec := poddomain.PodSpec{
		Name: "pod-integration-test",
		Overrides: map[string]any{
			"daytona.snapshot": "daytona-small",
		},
	}

	// Create.
	pod, conn, err := a.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID == "" {
		t.Fatal("expected non-empty pod ID")
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}

	id := pod.ID

	// Stop.
	if err := a.Stop(ctx, id); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Start.
	conn, err = a.Start(ctx, id)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector after Start")
	}

	// Connect.
	conn, err = a.Connect(ctx, id)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn.SSHConfig() == nil {
		t.Error("expected non-nil SSHConfig")
	}

	// Destroy.
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}
