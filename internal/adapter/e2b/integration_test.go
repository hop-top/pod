//go:build integration

package e2b

import (
	"context"
	"os"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

func TestIntegration_FullLifecycle(t *testing.T) {
	apiKey := os.Getenv("E2B_API_KEY")
	if apiKey == "" {
		t.Skip("E2B_API_KEY not set")
	}

	// NOTE: requires a real E2BClient implementation
	// wired to the HTTP API. This stub uses nil and will
	// panic if actually run without one.
	t.Skip(
		"real E2BClient implementation required; " +
			"stub only",
	)

	ctx, cancel := context.WithTimeout(
		context.Background(), 2*time.Minute,
	)
	defer cancel()

	var client E2BClient // wire real client here

	a, err := New(client)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "base",
			"e2b.timeout":  "5m",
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
	if conn.SSHConfig() != nil {
		t.Error("expected nil SSHConfig for E2B")
	}

	id := pod.ID

	// Connect.
	conn, err = a.Connect(ctx, id)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	// Exec.
	stdout, _, err := conn.Exec(ctx, "echo hello")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout == "" {
		t.Error("expected non-empty exec output")
	}

	// Destroy.
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}
