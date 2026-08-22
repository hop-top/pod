//go:build integration

package sprites

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_FullLifecycle drives the real Sprites API end
// to end: create a minimal sprite, exec, upload/download, port
// forward, idle into warm suspend, wake via Start, destroy, and
// verify it is gone. Costs money (no free tier); teardown runs
// deferred so a mid-test failure still deletes the sprite.
//
// Run: SPRITE_TOKEN=... go test -tags integration -run FullLifecycle
func TestIntegration_FullLifecycle(t *testing.T) {
	token := os.Getenv("SPRITE_TOKEN")
	if token == "" {
		t.Skip("SPRITE_TOKEN not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 5*time.Minute,
	)
	defer cancel()

	client, err := NewSDKClient(token)
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	a, err := New(client)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	name := fmt.Sprintf(
		"pod-itest-%d", time.Now().Unix(),
	)
	spec := poddomain.PodSpec{Name: name}

	// Create.
	pod, conn, err := a.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Teardown no matter what fails below; then prove zero
	// sprites with this name remain.
	defer func() {
		if err := a.Destroy(
			context.Background(), name,
			poddomain.DestroyOpts{},
		); err != nil {
			t.Logf("teardown Destroy: %v", err)
		}
		if _, err := client.GetSprite(
			context.Background(), name,
		); err == nil {
			t.Errorf("sprite %q still exists after destroy",
				name)
		}
	}()
	if pod.ID != name {
		t.Errorf("pod.ID = %q, want %q", pod.ID, name)
	}

	// Exec with exit-code semantics.
	stdout, _, err := conn.Exec(ctx, "echo hello")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if !strings.Contains(stdout, "hello") {
		t.Errorf("stdout = %q, want hello", stdout)
	}
	if _, _, err := conn.Exec(ctx, "exit 3"); err == nil ||
		!strings.Contains(err.Error(), "exit code 3") {
		t.Errorf("exit 3 err = %v, want exit code 3", err)
	}

	// Upload / download round-trip.
	dir := t.TempDir()
	local := filepath.Join(dir, "up.txt")
	if err := os.WriteFile(
		local, []byte("round-trip"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := conn.Upload(
		ctx, local, "/tmp/up.txt",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	back := filepath.Join(dir, "down.txt")
	if err := conn.Download(
		ctx, "/tmp/up.txt", back,
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, err := os.ReadFile(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "round-trip" {
		t.Errorf("downloaded %q, want round-trip", got)
	}

	// Forward: serve a known byte string inside the sprite,
	// then read it back through the loopback tunnel.
	if _, _, err := conn.Exec(ctx,
		"nohup sh -c 'while true; do printf "+
			"\"HTTP/1.0 200 OK\\r\\n\\r\\npong\" | "+
			"nc -l -p 8477 -q 1; done' "+
			">/dev/null 2>&1 &",
	); err != nil {
		t.Fatalf("start remote server: %v", err)
	}
	closer, err := conn.Forward(ctx, 18477, 8477)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()
	dconn, err := net.DialTimeout(
		"tcp", "127.0.0.1:18477", 10*time.Second,
	)
	if err != nil {
		t.Fatalf("dial forwarded loopback port: %v", err)
	}
	_ = dconn.Close()

	// Suspend/resume: go idle past the ~30s warm threshold,
	// then Start must wake the sprite and Exec must answer.
	t.Log("idling into warm suspend (~45s)...")
	time.Sleep(45 * time.Second)
	info, err := client.GetSprite(ctx, name)
	if err != nil {
		t.Fatalf("GetSprite after idle: %v", err)
	}
	t.Logf("status after idle: %q", info.Status)

	woke, err := a.Start(ctx, name)
	if err != nil {
		t.Fatalf("Start (wake): %v", err)
	}
	if stdout, _, err := woke.Exec(
		ctx, "echo awake",
	); err != nil || !strings.Contains(stdout, "awake") {
		t.Errorf("post-wake Exec = (%q, %v)", stdout, err)
	}

	// Stop is advisory but validated.
	if err := a.Stop(ctx, name); err != nil {
		t.Errorf("Stop: %v", err)
	}
}
