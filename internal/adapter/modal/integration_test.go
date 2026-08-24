//go:build integration

package modal

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_FullLifecycle drives the real Modal control
// plane end to end: create a minimal CPU sandbox, exec,
// upload/download, destroy, and verify a destroyed sandbox
// refuses exec. Costs money (per-second billing); the timeouts
// are short so any orphan self-terminates server-side.
//
//	Run: MODAL_TOKEN_ID=... MODAL_TOKEN_SECRET=... \
//		go test -tags integration -run FullLifecycle ./internal/adapter/modal/
func TestIntegration_FullLifecycle(t *testing.T) {
	if !CredentialsConfigured() {
		t.Skip("Modal credentials not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 4*time.Minute,
	)
	defer cancel()

	client, err := NewSDKClient()
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	a, err := New(client,
		// Belt and braces against orphans: even if the
		// deferred destroy never runs, the server kills the
		// sandbox at these horizons.
		WithTimeout(10*time.Minute),
		WithIdleTimeout(5*time.Minute),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Name: "pod-integration-test",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Logf("created sandbox %s", pod.ID)

	// Teardown before diagnosis: destroy runs even mid-failure.
	destroyed := false
	destroy := func() {
		if destroyed {
			return
		}
		destroyed = true
		dctx, dcancel := context.WithTimeout(
			context.Background(), time.Minute,
		)
		defer dcancel()
		if err := a.Destroy(
			dctx, pod.ID, poddomain.DestroyOpts{},
		); err != nil {
			t.Errorf("Destroy: %v", err)
		}
	}
	defer destroy()

	stdout, _, err := conn.Exec(ctx, "echo integration-ok")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if !strings.Contains(stdout, "integration-ok") {
		t.Fatalf("Exec stdout = %q", stdout)
	}

	// Native exit code path.
	if _, _, err := conn.Exec(ctx, "exit 7"); err == nil ||
		!strings.Contains(err.Error(), "exit status 7") {
		t.Fatalf("Exec exit-code err = %v", err)
	}

	// File round-trip.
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
	data, err := os.ReadFile(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "round-trip" {
		t.Fatalf("Download data = %q", data)
	}

	// Reconnect path.
	conn2, err := a.Connect(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if _, _, err := conn2.Exec(ctx, "true"); err != nil {
		t.Fatalf("Exec after Connect: %v", err)
	}

	// Zero-sandbox proof: after destroy, the sandbox must
	// refuse work.
	destroy()
	vctx, vcancel := context.WithTimeout(
		context.Background(), time.Minute,
	)
	defer vcancel()
	if _, _, err := conn.Exec(
		vctx, "echo still-alive",
	); err == nil {
		t.Fatal("sandbox still executes after Destroy")
	}
}

// TestIntegration_Tunnel exercises the forward path against a
// sandbox that declared an unencrypted port. The tunnel
// endpoint it creates is PUBLIC for the sandbox's lifetime —
// which is why this stays a separate, opt-in test and the
// sandbox serves only a static token to compare.
//
// Run: go test -tags integration -run Tunnel ./internal/adapter/modal/
func TestIntegration_Tunnel(t *testing.T) {
	if !CredentialsConfigured() {
		t.Skip("Modal credentials not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 4*time.Minute,
	)
	defer cancel()

	client, err := NewSDKClient()
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	a, err := New(client,
		WithImage("python:3.13-slim"),
		WithTimeout(10*time.Minute),
		WithIdleTimeout(5*time.Minute),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Name: "pod-integration-tunnel",
		Overrides: map[string]any{
			"modal.unencrypted_ports": "8000",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer func() {
		dctx, dcancel := context.WithTimeout(
			context.Background(), time.Minute,
		)
		defer dcancel()
		if err := a.Destroy(
			dctx, pod.ID, poddomain.DestroyOpts{},
		); err != nil {
			t.Errorf("Destroy: %v", err)
		}
	}()

	if _, _, err := conn.Exec(
		ctx,
		"mkdir -p /srv/www && echo tunnel-ok > /srv/www/t "+
			"&& cd /srv/www && "+
			"nohup python3 -m http.server 8000 "+
			">/dev/null 2>&1 &",
	); err != nil {
		t.Fatalf("start server: %v", err)
	}

	closer, err := conn.Forward(ctx, 18000, 8000)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	// Poll through the loopback relay until the server answers.
	deadline := time.Now().Add(90 * time.Second)
	for {
		body, err := localHTTPGet(
			ctx, "http://127.0.0.1:18000/t",
		)
		if err == nil &&
			strings.Contains(body, "tunnel-ok") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"tunnel never served: last err=%v", err,
			)
		}
		time.Sleep(3 * time.Second)
	}
}

// localHTTPGet fetches a URL and returns the body as a string.
func localHTTPGet(
	ctx context.Context, url string,
) (string, error) {
	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, url, nil,
	)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return string(data), err
}
