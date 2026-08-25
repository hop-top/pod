package exedev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	kitdomain "hop.top/kit/go/runtime/domain"

	poddomain "hop.top/pod/internal/domain"
)

// This test drives the real exe.dev control plane end to end and
// creates one real VM. It skips without credentials (and under
// -short, since it is compiled into the default build).
//
// Run: EXE_DEV_API_KEY=... go test -count=1 \
//	-run TestIntegration ./internal/adapter/exedev/ -v
//
// Teardown is unconditional: the VM created here is force-
// destroyed via t.Cleanup on a detached context, and teardown
// verifies the account reports it gone even when the test body
// already failed.

// integrationAdapter builds the adapter exactly as production
// wiring does — public surface only: NewHTTPClient then New —
// or skips the test when no credentials are present.
func integrationAdapter(t *testing.T) poddomain.Adapter {
	t.Helper()
	if testing.Short() {
		t.Skip("live exe.dev test; skipped with -short")
	}
	apiKey := os.Getenv("EXE_DEV_API_KEY")
	if apiKey == "" {
		t.Skip("EXE_DEV_API_KEY not set")
	}
	client, err := NewHTTPClient(apiKey)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	a, err := New(client)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// forceDestroy tears the VM down with Force on a detached
// context and verifies absence — the zero-VM proof, run even
// when the calling test already failed. Force makes it
// idempotent, so it is safe after the test body's own Destroy.
func forceDestroy(t *testing.T, a poddomain.Adapter, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(
		context.Background(), 2*time.Minute,
	)
	defer cancel()
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{Force: true},
	); err != nil {
		t.Errorf("teardown Destroy(%s): %v", id, err)
		return
	}
	if _, err := a.Connect(ctx, id); !errors.Is(
		err, kitdomain.ErrNotFound,
	) {
		t.Errorf(
			"teardown left vm %s visible (Connect err = %v)",
			id, err,
		)
	}
}

// freeLocalPort asks the OS for an unused loopback port; the
// local end of the tunnel must never be hardcoded.
func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate local port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

// TestIntegration_RoundTrip: create -> exec -> forward (HTTP 200
// through the tunnel) -> destroy -> verify gone.
func TestIntegration_RoundTrip(t *testing.T) {
	a := integrationAdapter(t)
	ctx, cancel := context.WithTimeout(
		context.Background(), 10*time.Minute,
	)
	defer cancel()

	name := fmt.Sprintf("pod-it-%d", os.Getpid())
	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Name: name,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Unconditional teardown: no VM may outlive the test, even
	// on assertion failure between here and the explicit
	// Destroy below.
	t.Cleanup(func() { forceDestroy(t, a, pod.ID) })

	if pod.ID != name {
		t.Errorf("pod.ID = %q, want %q", pod.ID, name)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf(
			"pod.Status = %v, want %v",
			pod.Status, poddomain.StatusRunning,
		)
	}
	if conn == nil {
		t.Fatal("Create returned nil connector")
	}

	// Exec. Create is synchronous upstream but the fresh
	// hostname may take a moment to resolve, so poll.
	var stdout string
	deadline := time.Now().Add(90 * time.Second)
	for {
		stdout, _, err = conn.Exec(ctx, "echo ok")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Exec echo ok: %v", err)
		}
		time.Sleep(3 * time.Second)
	}
	if got := strings.TrimSpace(stdout); got != "ok" {
		t.Fatalf("Exec stdout = %q, want ok", got)
	}

	// Serve a known payload inside the VM. The subshell +
	// redirects detach the server so the ssh session's streams
	// close and Exec returns.
	const remotePort = 8899
	const marker = "exedev-it-ok"
	stdout, _, err = conn.Exec(ctx, fmt.Sprintf(
		"mkdir -p /tmp/probe && "+
			"echo %s > /tmp/probe/index.html && "+
			"(nohup python3 -m http.server %d "+
			"--directory /tmp/probe >/dev/null 2>&1 &) && "+
			"echo started",
		marker, remotePort,
	))
	if err != nil {
		t.Fatalf("start remote server: %v", err)
	}
	if !strings.Contains(stdout, "started") {
		t.Fatalf("remote server start stdout = %q", stdout)
	}

	// Forward a free local port to the VM-side server and
	// demand a real HTTP 200 through the tunnel.
	localPort := freeLocalPort(t)
	closer, err := conn.Forward(ctx, localPort, remotePort)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	t.Cleanup(func() { _ = closer.Close() })

	url := fmt.Sprintf("http://127.0.0.1:%d/", localPort)
	deadline = time.Now().Add(60 * time.Second)
	var lastErr error
	for {
		resp, err := http.Get(url)
		lastErr = err
		if err == nil {
			body, _ := io.ReadAll(
				io.LimitReader(resp.Body, 1024),
			)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK &&
				strings.Contains(string(body), marker) {
				t.Logf(
					"MEASURED: HTTP 200 with payload "+
						"through ssh -L on 127.0.0.1:%d",
					localPort,
				)
				break
			}
			lastErr = fmt.Errorf(
				"status %d body %q", resp.StatusCode, body,
			)
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"no HTTP 200 through the tunnel within "+
					"60s (last: %v)", lastErr,
			)
		}
		time.Sleep(2 * time.Second)
	}

	// Destroy (no Force: the VM exists, plain rm must work),
	// then the connector lookup must report the VM gone.
	if err := a.Destroy(
		ctx, pod.ID, poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if _, err := a.Connect(ctx, pod.ID); !errors.Is(
		err, kitdomain.ErrNotFound,
	) {
		t.Fatalf(
			"Connect after Destroy err = %v, want ErrNotFound",
			err,
		)
	}
}
