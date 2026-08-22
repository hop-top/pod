//go:build integration

package docker

import (
	"context"
	"os/exec"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_DockerLifecycle requires a running Docker
// daemon with nvidia-container-toolkit. Run with:
//
//	go test -tags integration -run TestIntegration
func TestIntegration_DockerLifecycle(t *testing.T) {
	// An absent environment is not a failure: most contributors have
	// only the CLI for the adapter they work on, and the daytona and
	// e2b integration tests already skip this way.
	//
	// The binary is not enough. A Mac can have `docker` on PATH with
	// no daemon behind it — that is exactly what this machine does,
	// and LookPath alone let the test run and fail on a socket that
	// was never there. `docker info` is the cheapest question that
	// distinguishes "installed" from "usable".
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker binary not in PATH")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skipf("docker daemon not reachable: %v", err)
	}

	a := New()

	spec := poddomain.PodSpec{
		Name: "pod-integration-test",
		Overrides: map[string]any{
			"docker.image":   "alpine:latest",
			"docker.gpus":    "",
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
}
