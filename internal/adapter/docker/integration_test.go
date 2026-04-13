//go:build integration

package docker

import (
	"context"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_DockerLifecycle requires a running Docker
// daemon with nvidia-container-toolkit. Run with:
//
//	go test -tags integration -run TestIntegration
func TestIntegration_DockerLifecycle(t *testing.T) {
	a := New()

	spec := poddomain.PodSpec{
		Name: "pod-integration-test",
		Overrides: map[string]any{
			"docker.image": "alpine:latest",
			"docker.gpus":  "",
			"docker.runtime": "",
		},
	}

	ctx := context.Background()

	// Create.
	pod, conn, err := a.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		_ = a.Destroy(
			ctx, pod.ID, poddomain.DestroyOpts{},
		)
	})

	if pod.ID == "" {
		t.Fatal("pod.ID is empty")
	}
	if conn == nil {
		t.Fatal("connector is nil")
	}

	// Exec.
	out, _, err := conn.Exec(ctx, "echo hello")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if out == "" {
		t.Error("Exec returned empty stdout")
	}

	// Stop.
	if err := a.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// Start.
	conn2, err := a.Start(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn2 == nil {
		t.Fatal("reconnect connector is nil")
	}

	// Connect.
	conn3, err := a.Connect(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn3.SSHConfig() != nil {
		t.Error("SSHConfig should be nil")
	}

	// Destroy.
	if err := a.Destroy(
		ctx, pod.ID, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
}
