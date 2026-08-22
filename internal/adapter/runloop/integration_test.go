//go:build integration

package runloop

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// These tests drive the real Runloop API end to end and cost
// money. Both skip without credentials.
//
// Run: RUNLOOP_API_KEY=... go test -tags integration \
//	-run Integration ./internal/adapter/runloop/ -v
//
// Teardown is unconditional: every devbox created here is shut
// down via deferred cleanup on a detached context, and the
// lifecycle test ends by verifying the devbox reports shutdown.

func integrationAdapter(t *testing.T) *Adapter {
	t.Helper()
	apiKey := os.Getenv("RUNLOOP_API_KEY")
	if apiKey == "" {
		t.Skip("RUNLOOP_API_KEY not set")
	}
	client, err := NewHTTPClient(apiKey)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	a, err := New(
		client,
		WithSSHKeyDir(t.TempDir()),
		// Short leash: the devbox self-terminates even if
		// teardown below never runs.
		WithKeepAlive(15*time.Minute),
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// destroyAndVerify tears the devbox down on a detached context
// and verifies it reports a terminal state — the zero-devbox
// proof, run even when the calling test already failed.
func destroyAndVerify(t *testing.T, a *Adapter, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(
		context.Background(), 2*time.Minute,
	)
	defer cancel()
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{},
	); err != nil {
		t.Errorf("teardown Destroy(%s): %v", id, err)
		return
	}
	dbx, err := a.client.GetDevbox(ctx, id)
	if err != nil {
		t.Errorf("teardown verify GetDevbox(%s): %v", id, err)
		return
	}
	if dbx.Status != StatusShutdown &&
		dbx.Status != StatusFailure {
		t.Errorf(
			"teardown left devbox %s in %q", id, dbx.Status,
		)
	}
	t.Logf("teardown verified: devbox %s status %q",
		id, dbx.Status)
}

// TestIntegration_FullLifecycle: create -> exec -> upload ->
// download -> suspend -> resume -> exec -> shutdown -> verify
// gone.
func TestIntegration_FullLifecycle(t *testing.T) {
	a := integrationAdapter(t)
	ctx, cancel := context.WithTimeout(
		context.Background(), 10*time.Minute,
	)
	defer cancel()

	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Name: "pod-adapter-verify",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer destroyAndVerify(t, a, pod.ID)

	// Exec.
	stdout, _, err := conn.Exec(ctx, "echo live-probe")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if !strings.Contains(stdout, "live-probe") {
		t.Fatalf("Exec stdout = %q", stdout)
	}

	// Exec: non-zero exit surfaces as error.
	if _, _, err := conn.Exec(ctx, "exit 7"); err == nil ||
		!strings.Contains(err.Error(), "exited 7") {
		t.Fatalf("Exec exit 7 err = %v", err)
	}

	// Upload / download roundtrip.
	dir := t.TempDir()
	local := filepath.Join(dir, "up.txt")
	payload := fmt.Sprintf("roundtrip %d", time.Now().Unix())
	if err := os.WriteFile(
		local, []byte(payload), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := conn.Upload(ctx, local, "up.txt"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	back := filepath.Join(dir, "back.txt")
	if err := conn.Download(
		ctx, "up.txt", back,
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(back)
	if string(got) != payload {
		t.Fatalf("roundtrip = %q, want %q", got, payload)
	}

	// Suspend / resume (disk-only snapshot; daemons restart).
	if err := a.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	conn2, err := a.Start(ctx, pod.ID)
	if err != nil {
		t.Fatalf("Start after Stop: %v", err)
	}
	stdout, _, err = conn2.Exec(ctx, "cat up.txt")
	if err != nil {
		t.Fatalf("Exec after resume: %v", err)
	}
	if string(got) != payload || !strings.Contains(
		stdout, "roundtrip",
	) {
		t.Fatalf(
			"disk state lost across suspend/resume: %q",
			stdout,
		)
	}
}

// TestIntegration_SSHLocalForwardProbe re-measures THE gate
// behind Forward/CanForward: `ssh -L` carrying traffic through
// Runloop's TLS ProxyCommand. First measured PASS 2026-08-22
// (raw ssh; devbox-served payload arrived on a local loopback
// port, twice); this test now exercises the shipped path —
// connector.Forward — end to end.
//
// The remote server MUST start via ExecuteAsync: a command that
// leaves background children never reaches "completed" (measured
// live; it starved execute_sync into a 408 on 2026-08-22), so
// Exec would time out on it by design.
func TestIntegration_SSHLocalForwardProbe(t *testing.T) {
	for _, bin := range []string{"ssh", "openssl"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not in PATH", bin)
		}
	}
	a := integrationAdapter(t)
	ctx, cancel := context.WithTimeout(
		context.Background(), 10*time.Minute,
	)
	defer cancel()

	pod, conn, err := a.Create(ctx, poddomain.PodSpec{
		Name: "pod-sshl-probe",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer destroyAndVerify(t, a, pod.ID)

	if conn.SSHConfig() == nil {
		t.Fatal("SSHConfig not materialized")
	}

	// Serve a known payload inside the devbox — via
	// ExecuteAsync, because the daemon keeps the execution
	// "running" forever.
	start, err := a.client.ExecuteAsync(ctx, pod.ID,
		"mkdir -p /tmp/probe && "+
			"echo runloop-sshl-probe-ok > /tmp/probe/index.html && "+
			"nohup python3 -m http.server 8899 "+
			"--directory /tmp/probe "+
			">/tmp/probe/server.log 2>&1 & sleep 1; echo started",
	)
	if err != nil {
		t.Fatalf("start remote server: %v", err)
	}
	// Wait for the shell to have run (stdout flushed); the
	// execution itself stays "running" while the daemon lives.
	if _, err := a.client.WaitForExecution(
		ctx, pod.ID, start.ExecutionID,
		[]string{ExecRunning, ExecCompleted}, 25,
	); err != nil {
		t.Fatalf("wait remote server start: %v", err)
	}

	// Free local port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	localPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	// The probe itself, on the shipped path: connector.Forward
	// opens `ssh -L` through the TLS ProxyCommand.
	closer, err := conn.Forward(ctx, localPort, 8899)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	// Poll the forwarded port.
	deadline := time.Now().Add(45 * time.Second)
	url := fmt.Sprintf("http://127.0.0.1:%d/", localPort)
	var lastErr error
	for {
		resp, err := http.Get(url)
		lastErr = err
		if err == nil {
			body := make([]byte, 64)
			n, _ := resp.Body.Read(body)
			resp.Body.Close()
			if strings.Contains(
				string(body[:n]), "runloop-sshl-probe-ok",
			) {
				t.Logf("MEASURED: connector.Forward " +
					"carries traffic through the " +
					"ProxyCommand (ssh -L).")
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"MEASURED: ssh -L did NOT carry traffic "+
					"within 45s (last err: %v). Revisit "+
					"CanForward.", lastErr,
			)
		}
		time.Sleep(2 * time.Second)
	}
}
