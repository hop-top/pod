//go:build integration

package e2b

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_FullLifecycle drives the real E2B API end to end:
// create a minimal sandbox, exec, upload/download, destroy, and
// verify it is gone. Costs money; keep the timeout short so any
// orphan self-terminates.
//
// Run: E2B_API_KEY=... go test -tags integration -run FullLifecycle
func TestIntegration_FullLifecycle(t *testing.T) {
	apiKey := os.Getenv("E2B_API_KEY")
	if apiKey == "" {
		t.Skip("E2B_API_KEY not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 2*time.Minute,
	)
	defer cancel()

	client, err := NewHTTPClient(apiKey)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}

	a, err := New(client)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"e2b.template": "base",
			// Short leash: the sandbox self-terminates even if
			// teardown below never runs.
			"e2b.timeout": "2m",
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
	t.Logf("created sandbox %s", id)

	// Whatever happens below, the sandbox dies.
	defer func() {
		if err := a.Destroy(
			ctx, id, poddomain.DestroyOpts{},
		); err != nil {
			t.Logf(
				"teardown destroy (may already be "+
					"destroyed): %v", err,
			)
		}
	}()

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
	if strings.TrimSpace(stdout) != "hello" {
		t.Errorf("stdout = %q, want hello", stdout)
	}

	// Upload + download round-trip.
	local := t.TempDir() + "/up.txt"
	if err := os.WriteFile(
		local, []byte("round-trip\n"), 0o600,
	); err != nil {
		t.Fatalf("write local: %v", err)
	}
	if err := conn.Upload(
		ctx, local, "/tmp/up.txt",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	back := t.TempDir() + "/down.txt"
	if err := conn.Download(
		ctx, "/tmp/up.txt", back,
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	data, err := os.ReadFile(back)
	if err != nil {
		t.Fatalf("read downloaded: %v", err)
	}
	if string(data) != "round-trip\n" {
		t.Errorf("downloaded = %q", data)
	}

	// Destroy, then verify it is really gone.
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	infos, err := client.ListSandboxes(ctx)
	if err != nil {
		t.Fatalf("ListSandboxes: %v", err)
	}
	for _, info := range infos {
		if info.ID == id {
			t.Fatalf(
				"sandbox %s still listed after destroy",
				id,
			)
		}
	}
}
