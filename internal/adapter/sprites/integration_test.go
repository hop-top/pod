//go:build integration

package sprites

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// TestIntegration_FullLifecycle drives the real Sprites API end
// to end: create a minimal sprite, exec, upload/download, port
// forward, idle into suspend, wake via Start, destroy, and prove
// zero sprites remain. Costs money (no free tier).
//
// Harness discipline, learned from a run that orphaned a sprite:
//
//   - Every step runs under its own seconds-scale deadline and
//     is raced by a local watchdog, so a wedged SDK call fails
//     in seconds naming the step — never a 10m goroutine dump.
//   - Progress is written unbuffered to a log file (path in the
//     ITEST_LOG env var, or a temp file) — a killed binary keeps
//     everything logged up to the kill.
//   - Teardown survives binary death: a detached shell reaper is
//     spawned BEFORE create and deletes the exact sprite name
//     via plain curl on its own timer. SIGKILL of the test
//     binary (go test timeout) cannot touch it. In-process
//     deferred teardown + zero-proof still run on normal exits;
//     the reaper's late DELETE then 404s harmlessly.
//
// Run: SPRITE_TOKEN=... go test -tags integration -run FullLifecycle
func TestIntegration_FullLifecycle(t *testing.T) {
	token := os.Getenv("SPRITE_TOKEN")
	if token == "" {
		t.Skip("SPRITE_TOKEN not set")
	}

	logPath := os.Getenv("ITEST_LOG")
	if logPath == "" {
		logPath = filepath.Join(
			t.TempDir(), "itest.log",
		)
	}
	logf, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644,
	)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer logf.Close()
	logln := func(format string, a ...any) {
		fmt.Fprintf(logf, "%s %s\n",
			time.Now().Format("15:04:05.000"),
			fmt.Sprintf(format, a...))
		logf.Sync()
	}
	t.Logf("progress log: %s", logPath)

	// step runs fn under its own deadline, raced by a watchdog
	// so even a ctx-ignoring wedge fails the test in seconds
	// with the step named.
	step := func(name string, d time.Duration,
		fn func(ctx context.Context) error,
	) {
		t.Helper()
		ctx, cancel := context.WithTimeout(
			context.Background(), d,
		)
		defer cancel()
		start := time.Now()
		done := make(chan error, 1)
		go func() { done <- fn(ctx) }()
		select {
		case err := <-done:
			if err != nil {
				logln("STEP %s FAIL after %s: %v",
					name,
					time.Since(start).Round(time.Millisecond),
					err)
				t.Fatalf("step %s: %v", name, err)
			}
			logln("STEP %s ok in %s", name,
				time.Since(start).Round(time.Millisecond))
		case <-time.After(d + 15*time.Second):
			logln("STEP %s WEDGED (ignored ctx)", name)
			t.Fatalf("step %s wedged past its deadline "+
				"(ctx ignored)", name)
		}
	}

	name := fmt.Sprintf("pod-itest-%d", time.Now().Unix())
	logln("=== lifecycle start sprite=%s ===", name)

	// Detached reaper: survives SIGKILL of this binary. Exact
	// name, own 6-minute timer, token via environment (never
	// argv). A DELETE after normal teardown just 404s.
	reaper := exec.Command("/bin/sh", "-c",
		`sleep 360; curl -fsS -m 30 -X DELETE `+
			`-H "Authorization: Bearer $SPRITE_TOKEN" `+
			`"https://api.sprites.dev/v1/sprites/$REAP_NAME" `+
			`>/dev/null 2>&1`)
	reaper.Env = append(os.Environ(), "REAP_NAME="+name)
	if err := reaper.Start(); err != nil {
		t.Fatalf("start reaper: %v", err)
	}
	logln("reaper pid=%d armed (360s)", reaper.Process.Pid)
	defer reaper.Process.Release()

	client, err := NewSDKClient(token)
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	a, err := New(client)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// In-process teardown + zero-proof for every normal exit,
	// including t.Fatalf: delete, prove gone via the SDK, prove
	// gone via SDK-independent plain REST.
	defer func() {
		ctx, cancel := context.WithTimeout(
			context.Background(), 60*time.Second,
		)
		defer cancel()
		if err := a.Destroy(
			ctx, name, poddomain.DestroyOpts{},
		); err != nil {
			logln("teardown destroy: %v", err)
		}
		if _, err := client.GetSprite(ctx, name); err == nil {
			logln("ZERO-PROOF FAILED: sprite still exists")
			t.Errorf("sprite %q still exists after destroy",
				name)
			return
		}
		req, _ := http.NewRequestWithContext(ctx,
			http.MethodGet,
			"https://api.sprites.dev/v1/sprites/"+name, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logln("zero-proof REST get: %v", err)
			return
		}
		resp.Body.Close()
		logln("zero-proof: REST GET -> %d", resp.StatusCode)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("REST GET after destroy = %d, want 404",
				resp.StatusCode)
		}
	}()

	var conn poddomain.Connector
	step("create", 60*time.Second,
		func(ctx context.Context) error {
			pod, c, err := a.Create(ctx, poddomain.PodSpec{
				Name: name,
			})
			if err != nil {
				return err
			}
			if pod.ID != name {
				return fmt.Errorf(
					"pod.ID = %q, want %q", pod.ID, name)
			}
			conn = c
			return nil
		})

	step("exec-echo", 45*time.Second,
		func(ctx context.Context) error {
			stdout, _, err := conn.Exec(ctx, "echo hello")
			if err != nil {
				return err
			}
			if !strings.Contains(stdout, "hello") {
				return fmt.Errorf(
					"stdout = %q, want hello", stdout)
			}
			return nil
		})

	step("exec-exit3", 45*time.Second,
		func(ctx context.Context) error {
			_, _, err := conn.Exec(ctx, "exit 3")
			if err == nil || !strings.Contains(
				err.Error(), "exit code 3",
			) {
				return fmt.Errorf(
					"err = %v, want exit code 3", err)
			}
			return nil
		})

	dir := t.TempDir()
	step("upload", 45*time.Second,
		func(ctx context.Context) error {
			local := filepath.Join(dir, "up.txt")
			if err := os.WriteFile(
				local, []byte("round-trip"), 0o644,
			); err != nil {
				return err
			}
			return conn.Upload(ctx, local, "/tmp/up.txt")
		})

	step("download", 45*time.Second,
		func(ctx context.Context) error {
			back := filepath.Join(dir, "down.txt")
			if err := conn.Download(
				ctx, "/tmp/up.txt", back,
			); err != nil {
				return err
			}
			got, err := os.ReadFile(back)
			if err != nil {
				return err
			}
			if string(got) != "round-trip" {
				return fmt.Errorf(
					"downloaded %q, want round-trip", got)
			}
			return nil
		})

	// Forward: serve real bytes inside the sprite, then read
	// them back through the loopback tunnel end to end.
	step("forward", 60*time.Second,
		func(ctx context.Context) error {
			if _, _, err := conn.Exec(ctx,
				"nohup python3 -m http.server 8477 "+
					"--bind 127.0.0.1 >/dev/null 2>&1 & "+
					"sleep 1",
			); err != nil {
				return fmt.Errorf("start remote server: %w",
					err)
			}
			closer, err := conn.Forward(ctx, 18477, 8477)
			if err != nil {
				return err
			}
			defer closer.Close()
			hc := &http.Client{Timeout: 15 * time.Second}
			resp, err := hc.Get("http://127.0.0.1:18477/")
			if err != nil {
				return fmt.Errorf(
					"GET through tunnel: %w", err)
			}
			resp.Body.Close()
			logln("  tunnel GET -> %d", resp.StatusCode)
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf(
					"tunnel GET = %d, want 200",
					resp.StatusCode)
			}
			return nil
		})

	// Suspend/resume: idle past the ~30s warm threshold, then
	// Start must wake the sprite and exec must answer.
	logln("idling toward suspend (45s)...")
	time.Sleep(45 * time.Second)

	step("status-after-idle", 20*time.Second,
		func(ctx context.Context) error {
			info, err := client.GetSprite(ctx, name)
			if err != nil {
				return err
			}
			logln("  status after idle: %q", info.Status)
			return nil
		})

	step("wake", 90*time.Second,
		func(ctx context.Context) error {
			woke, err := a.Start(ctx, name)
			if err != nil {
				return err
			}
			stdout, _, err := woke.Exec(ctx, "echo awake")
			if err != nil {
				return err
			}
			if !strings.Contains(stdout, "awake") {
				return fmt.Errorf(
					"post-wake stdout = %q", stdout)
			}
			return nil
		})

	step("stop", 20*time.Second,
		func(ctx context.Context) error {
			return a.Stop(ctx, name)
		})

	logln("=== lifecycle done; teardown runs deferred ===")
}
