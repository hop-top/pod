// Command pod is the GPU pod lifecycle manager CLI.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	kitbus "hop.top/kit/go/runtime/bus"

	"hop.top/pod/internal/adapter/aws"
	"hop.top/pod/internal/adapter/daytona"
	"hop.top/pod/internal/adapter/digitalocean"
	dockeradapter "hop.top/pod/internal/adapter/docker"
	"hop.top/pod/internal/adapter/e2b"
	"hop.top/pod/internal/adapter/gcloud"
	"hop.top/pod/internal/adapter/hetzner"
	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/adapter/skypilot"
	"hop.top/pod/internal/adapter/sshonly"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

func main() {
	err := run()
	if err == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(cli.ExitCodeFor(err))
}

func run() error {
	dbPath, err := defaultDBPath()
	if err != nil {
		return err
	}

	// In-memory event bus: domain.Service publishes pre/post
	// events here, kit/runtime/policy.Engine subscribes to the
	// veto-able pre-* topics. Single bus per process — pod is a
	// short-lived CLI so we tear down via the deferred unwire
	// before main returns (best-effort; OS reclaims on exit).
	eventBus := kitbus.New()
	pub := domain.NewBusPublisher(eventBus)

	unwire, err := cli.WirePolicyToBus(eventBus)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	defer unwire()

	adapters := discoverAdapters()
	comp, err := domain.Bootstrap(dbPath, pub, adapters...)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}

	app := cli.New(comp)
	return app.Root.Execute(context.Background())
}

// discoverAdapters registers adapters based on available
// binaries, config, and environment. Mock and SSH-only are
// always available.
func discoverAdapters() []domain.Adapter {
	var adapters []domain.Adapter

	// Always available.
	adapters = append(adapters, mock.New(nil, nil))

	sshAdapter, err := sshonly.New(nil, nil)
	if err == nil {
		adapters = append(adapters, sshAdapter)
	}

	// SkyPilot: available if `sky` binary in PATH.
	if _, err := exec.LookPath("sky"); err == nil {
		adapters = append(adapters,
			skypilot.New(nil))
	}

	// Daytona: available if `daytona` binary in PATH.
	if _, err := exec.LookPath("daytona"); err == nil {
		adapters = append(adapters,
			daytona.New(nil))
	}

	// Docker: available if `docker` binary in PATH.
	if _, err := exec.LookPath("docker"); err == nil {
		adapters = append(adapters,
			dockeradapter.New())
	}

	// DigitalOcean: available if `doctl` binary in PATH.
	if _, err := exec.LookPath("doctl"); err == nil {
		adapters = append(adapters,
			digitalocean.New())
	}

	// Hetzner: available if `hcloud` binary in PATH.
	if _, err := exec.LookPath("hcloud"); err == nil {
		adapters = append(adapters,
			hetzner.New())
	}

	// GCP: available if `gcloud` binary in PATH.
	if _, err := exec.LookPath("gcloud"); err == nil {
		adapters = append(adapters,
			gcloud.New())
	}

	// AWS: available if `aws` binary in PATH.
	if _, err := exec.LookPath("aws"); err == nil {
		adapters = append(adapters,
			aws.New())
	}

	// E2B: available if E2B_API_KEY is set.
	if key := os.Getenv("E2B_API_KEY"); key != "" {
		// E2B requires a real client; skip if no SDK
		// configured. Users install via `pod adapter
		// install e2b`.
		_ = key
		_ = e2b.New // reference to avoid unused import
	}

	return adapters
}

func defaultDBPath() (string, error) {
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dataDir := filepath.Join(
		dir, ".local", "share", "pod",
	)
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return filepath.Join(dataDir, "pods.db"), nil
}
