//go:build integration

package runpod

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// These tests drive the real Runpod API end to end and cost
// money. All skip without credentials.
//
// Run: RUNPOD_API_KEY=... go test -tags integration \
//	-run Integration ./internal/adapter/runpod/ -v
//
// Cost posture: the lifecycle test rents the CHEAPEST thing
// Runpod sells — a small COMMUNITY-cloud CPU pod picked from the
// live catalog — for minutes, targets it by exact ID only, and
// tears it down through three independent layers:
//
//  1. in-test teardown + zero-pod proof, run even on failure;
//  2. a kill-surviving watchdog process (a plain defer dies
//     with the binary; the watchdog does not) that terminates
//     the pod by ID after a hard deadline;
//  3. DELETE being idempotent-by-tolerance (404 == already gone)
//     so layers 1 and 2 cannot fight.

func integrationClient(t *testing.T) *HTTPClient {
	t.Helper()
	apiKey := os.Getenv("RUNPOD_API_KEY")
	if apiKey == "" {
		t.Skip("RUNPOD_API_KEY not set")
	}
	c, err := NewHTTPClient(apiKey)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	return c
}

// cheapestCPUFlavor picks the lowest-priced CPU flavor from the
// live catalog so the test never hardcodes a flavor the catalog
// may have retired.
func cheapestCPUFlavor(
	t *testing.T, c *HTTPClient,
) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(
		context.Background(), 30*time.Second,
	)
	defer cancel()
	// Live shape (captured 2026-08-22): {"cpus":[{"id","group",
	// "name","price":{"securePerVcpu","serverlessPerVcpu"},
	// "ramGbPerVcpu","vcpu":{"min","max"}}]} — the spec-derived
	// cpuTypes/communitySpot shape never existed on the wire.
	var out struct {
		CPUTypes []struct {
			ID    string `json:"id"`
			Price struct {
				SecurePerVcpu float64 `json:"securePerVcpu"`
			} `json:"price"`
			VCPU struct {
				Min int `json:"min"`
			} `json:"vcpu"`
		} `json:"cpus"`
	}
	if err := c.api(
		ctx, http.MethodGet, "/v2/catalog/cpus", nil, &out,
	); err != nil {
		t.Fatalf("list CPU catalog: %v", err)
	}
	if len(out.CPUTypes) == 0 {
		t.Fatal("CPU catalog is empty")
	}
	types := out.CPUTypes
	// Cheapest = lowest per-vCPU price x minimum vCPU count the
	// flavor allows (vcpu.min, power-of-two; billing is per vCPU).
	sort.Slice(types, func(i, j int) bool {
		price := func(k int) float64 {
			min := types[k].VCPU.Min
			if min < 1 {
				min = 1
			}
			return types[k].Price.SecurePerVcpu * float64(min)
		}
		return price(i) < price(j)
	})
	t.Logf("cheapest CPU flavor: %s", types[0].ID)
	return types[0].ID
}

// spawnWatchdog starts a detached process that terminates the
// pod by exact ID after delay, surviving the test binary's death
// (SIGKILL included). The API key rides the child's environment,
// never argv, so `ps` cannot leak it.
func spawnWatchdog(
	t *testing.T, apiKey, podID string, delay time.Duration,
) {
	t.Helper()
	script := fmt.Sprintf(
		`sleep %d; curl -sS -m 30 -X DELETE `+
			`-H "Authorization: Bearer $RUNPOD_API_KEY" `+
			`https://api.runpod.io/v2/pods/%s >/dev/null 2>&1`,
		int(delay.Seconds()), podID,
	)
	cmd := exec.Command("nohup", "sh", "-c", script)
	cmd.Env = append(
		os.Environ(), "RUNPOD_API_KEY="+apiKey,
	)
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Fatalf("spawn watchdog: %v", err)
	}
	// Detach: the watchdog must not become a zombie tied to us.
	if err := cmd.Process.Release(); err != nil {
		t.Logf("watchdog release: %v", err)
	}
	t.Logf(
		"watchdog pid armed: terminates %s in %s", podID, delay,
	)
}

// destroyAndVerify tears the pod down on a detached context and
// proves it is gone — the zero-pod proof, run even when the
// calling test already failed.
func destroyAndVerify(
	t *testing.T, a *Adapter, c *HTTPClient, id string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(
		context.Background(), 2*time.Minute,
	)
	defer cancel()
	if err := a.Destroy(
		ctx, id, poddomain.DestroyOpts{},
	); err != nil {
		t.Errorf("Destroy(%s): %v", id, err)
	}
	// Proof layer 1: GetPod answers 404 or TERMINATED.
	pod, err := c.GetPod(ctx, id)
	if err != nil {
		var apiErr *APIError
		if !errors.As(err, &apiErr) ||
			apiErr.StatusCode != http.StatusNotFound {
			t.Errorf("post-destroy GetPod(%s): %v", id, err)
		}
	} else if pod.Status != StatusTerminated {
		t.Errorf(
			"post-destroy pod %s status = %s, want "+
				"TERMINATED/404", id, pod.Status,
		)
	}
	// Proof layer 2: the account's pod list no longer carries
	// the exact ID.
	pods, err := c.ListPods(ctx)
	if err != nil {
		t.Errorf("post-destroy ListPods: %v", err)
		return
	}
	for _, p := range pods {
		if p.ID == id {
			t.Errorf(
				"pod %s still listed after destroy "+
					"(status %s)", id, p.Status,
			)
		}
	}
	t.Logf("zero-pod proof: %s gone from list of %d",
		id, len(pods))
}

// TestIntegrationLifecycle is the full honest-verbs measurement:
// create (cheapest CPU pod) -> exec -> stop (EXITED, cost 0) ->
// start -> destroy + zero-pod proof.
func TestIntegrationLifecycle(t *testing.T) {
	c := integrationClient(t)
	apiKey := os.Getenv("RUNPOD_API_KEY")

	a, err := New(c, WithBootTimeout(8*time.Minute))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	flavor := cheapestCPUFlavor(t, c)
	image := os.Getenv("RUNPOD_TEST_IMAGE")
	if image == "" {
		// Official Runpod base image: stays alive and honors
		// the PUBLIC_KEY sshd convention.
		image = "runpod/base:1.1.0-ubuntu2404"
	}

	spec := poddomain.PodSpec{
		Provider: poddomain.ProviderRunpod,
		Name:     "pod-adapter-itest",
		Image:    image,
		CPU:      2,
		Disk:     10,
		Overrides: map[string]any{
			"runpod.cpu_flavor": flavor,
			"runpod.cloud":      "community",
		},
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 12*time.Minute,
	)
	defer cancel()

	pod, conn, err := a.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Teardown layers arm the moment the ID exists.
	spawnWatchdog(t, apiKey, pod.ID, 20*time.Minute)
	defer destroyAndVerify(t, a, c, pod.ID)
	t.Logf("created pod %s (metadata %v)",
		pod.ID, pod.Metadata)

	// Exec, when the machine gave us a direct endpoint.
	if cfg := conn.SSHConfig(); cfg != nil {
		stdout, stderr, execErr := conn.Exec(
			ctx, "uname -a && id",
		)
		t.Logf("exec: out=%q err=%q errv=%v",
			stdout, stderr, execErr)
	} else {
		t.Log("no SSH endpoint reported; exec unmeasured")
	}

	// Stop: EXITED + compute cost at zero is the billing truth
	// this adapter's Stop claims.
	if err := a.Stop(ctx, pod.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	stopped, err := c.GetPod(ctx, pod.ID)
	if err != nil {
		t.Fatalf("GetPod after stop: %v", err)
	}
	if stopped.Status != StatusExited {
		t.Errorf("post-stop status = %s, want EXITED",
			stopped.Status)
	}
	if stopped.CostPerHr != 0 {
		t.Errorf(
			"post-stop cost = %v $/hr, want 0 (stopped "+
				"pods bill storage only)", stopped.CostPerHr,
		)
	}

	// Start: back to RUNNING on the same host.
	if _, err := a.Start(ctx, pod.ID); err != nil {
		t.Fatalf("Start: %v", err)
	}
	resumed, err := c.GetPod(ctx, pod.ID)
	if err != nil {
		t.Fatalf("GetPod after start: %v", err)
	}
	if resumed.Status != StatusRunning {
		t.Errorf("post-start status = %s, want RUNNING",
			resumed.Status)
	}
}

// TestIntegrationForwardProbe measures the one claim the
// connector refuses to make unmeasured: that `ssh -L` through
// the direct endpoint carries traffic. A pass here is the
// evidence required to flip CanForward to true.
//
// Gated separately (RUNPOD_LIVE_FORWARD=1) because it needs a
// machine with a public IP and rents one just to measure.
func TestIntegrationForwardProbe(t *testing.T) {
	if os.Getenv("RUNPOD_LIVE_FORWARD") != "1" {
		t.Skip("RUNPOD_LIVE_FORWARD not set")
	}
	c := integrationClient(t)
	apiKey := os.Getenv("RUNPOD_API_KEY")
	a, err := New(c, WithBootTimeout(8*time.Minute))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	flavor := cheapestCPUFlavor(t, c)
	spec := poddomain.PodSpec{
		Provider: poddomain.ProviderRunpod,
		Name:     "pod-adapter-fwdprobe",
		Image:    "runpod/base:1.1.0-ubuntu2404",
		CPU:      2,
		Disk:     10,
		Overrides: map[string]any{
			"runpod.cpu_flavor": flavor,
			"runpod.ports":      "8000/tcp",
		},
	}
	ctx, cancel := context.WithTimeout(
		context.Background(), 15*time.Minute,
	)
	defer cancel()

	pod, conn, err := a.Create(ctx, spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	spawnWatchdog(t, apiKey, pod.ID, 25*time.Minute)
	defer destroyAndVerify(t, a, c, pod.ID)

	if cfg := conn.SSHConfig(); cfg == nil {
		t.Fatal("no SSH endpoint; cannot measure forward")
	}

	// A server the tunnel can prove itself against.
	_, _, err = conn.Exec(ctx,
		"nohup python3 -m http.server 8000 "+
			">/tmp/http.log 2>&1 & sleep 1; echo started")
	if err != nil {
		t.Fatalf("start remote server: %v", err)
	}

	closer, err := conn.Forward(ctx, 18000, 8000)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	// Give ssh a moment to establish, then measure.
	deadline := time.Now().Add(30 * time.Second)
	for {
		out, probeErr := exec.CommandContext(
			ctx, "curl", "-sS", "-m", "5",
			"http://127.0.0.1:18000/",
		).CombinedOutput()
		if probeErr == nil &&
			strings.Contains(
				string(out), "Directory listing",
			) {
			t.Log(
				"MEASURED: ssh -L carried HTTP through the " +
					"direct endpoint — evidence to flip " +
					"CanForward",
			)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"forward never carried traffic: %v / %s",
				probeErr, out,
			)
		}
		time.Sleep(2 * time.Second)
	}
}
