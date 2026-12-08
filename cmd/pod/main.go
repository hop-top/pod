// Command pod is the GPU pod lifecycle manager CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"hop.top/kit/go/console/output"
	"hop.top/kit/go/core/xdg"
	kitbus "hop.top/kit/go/runtime/bus"

	"hop.top/pod/internal/adapter/aws"
	"hop.top/pod/internal/adapter/daytona"
	"hop.top/pod/internal/adapter/digitalocean"
	dockeradapter "hop.top/pod/internal/adapter/docker"
	"hop.top/pod/internal/adapter/e2b"
	"hop.top/pod/internal/adapter/exedev"
	"hop.top/pod/internal/adapter/gcloud"
	"hop.top/pod/internal/adapter/hetzner"
	"hop.top/pod/internal/adapter/mock"
	modaladapter "hop.top/pod/internal/adapter/modal"
	"hop.top/pod/internal/adapter/openshell"
	"hop.top/pod/internal/adapter/runloop"
	"hop.top/pod/internal/adapter/runpod"
	"hop.top/pod/internal/adapter/skypilot"
	spritesadapter "hop.top/pod/internal/adapter/sprites"
	"hop.top/pod/internal/adapter/sshonly"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
	podruntime "hop.top/pod/internal/runtime"
)

func main() {
	// Internal helper, not a CLI verb: the detached process
	// SupervisorService starts to bridge the supervisor socket over
	// ssh. It needs no database, adapters or policy wiring, so it is
	// handled before any of that is built.
	if len(os.Args) > 2 && os.Args[1] == "supervisor" && os.Args[2] == "bridge" {
		if err := podruntime.BridgeMain(os.Args[3:]); err != nil {
			fmt.Fprintf(os.Stderr, "pod supervisor bridge: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		// Structured envelopes carry the authoritative exit code and
		// were already rendered to stderr by kit's RunE middleware;
		// re-printing them here would duplicate the diagnostic.
		if code := exitCodeFromEnvelope(err); code != 0 {
			os.Exit(code)
		}
		// Context cancellation is the one signal not modeled as an
		// envelope (it comes from the cobra/fang plumbing).
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		// Policy denials arrive as kit's *policy.PolicyDeniedError,
		// which carries no envelope of its own; ExitCodeFor maps it
		// to the conflict code (4) so CI can tell a refused
		// operation apart from a generic failure.
		os.Exit(cli.ExitCodeFor(err))
	}
}

// exitCodeFromEnvelope returns the exit code carried by a structured
// *output.Error envelope (usage=2, not-found=3, conflict=4, ...), or 0
// when err does not unwrap to one.
func exitCodeFromEnvelope(err error) int {
	var ce interface{ AsCLIError() *output.Error }
	if errors.As(err, &ce) {
		if out := ce.AsCLIError(); out != nil && out.ExitCode != 0 {
			return out.ExitCode
		}
	}
	return 0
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

	// A nil pinger makes New fail, so passing one is what keeps the
	// "always available" promise above true. Dropping the adapter on
	// error is silent by design here -- there is no logger this
	// early -- which is exactly how ssh went missing before.
	sshAdapter, err := sshonly.New(nil, &sshonly.TCPPinger{})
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

	// OpenShell: available if `openshell` binary in PATH.
	if _, err := exec.LookPath("openshell"); err == nil {
		adapters = append(adapters,
			openshell.New(nil))
	}

	// E2B: available if E2B_API_KEY is set. Both constructors can
	// only fail on inputs this guard already rules out (empty key,
	// nil client), but their errors are still checked the way
	// sshonly's is above: dropping an adapter silently is how ssh
	// went missing, and the discover tests pin this exact shape.
	if key := os.Getenv("E2B_API_KEY"); key != "" {
		if client, err := e2b.NewHTTPClient(key); err == nil {
			if e2bAdapter, err := e2b.New(client); err == nil {
				adapters = append(adapters, e2bAdapter)
			}
		}
	}

	// Runloop: available if RUNLOOP_API_KEY is set — same shape
	// and same reasoning as e2b above: the env var is the whole
	// discovery condition, constructor errors are checked rather
	// than swallowed, and the discover tests pin the outcome.
	if key := os.Getenv("RUNLOOP_API_KEY"); key != "" {
		if client, err := runloop.NewHTTPClient(key); err == nil {
			if rlAdapter, err := runloop.New(client); err == nil {
				adapters = append(adapters, rlAdapter)
			}
		}
	}

	// Sprites: available if SPRITE_TOKEN is set — the same env var
	// the sprite CLI and SDK examples use (`Authorization: Bearer
	// $SPRITE_TOKEN`). Same shape as e2b above: the guard already
	// rules out the empty-token error, but both constructors stay
	// checked so a silently dropped adapter cannot recur.
	if token := os.Getenv("SPRITE_TOKEN"); token != "" {
		if client, err := spritesadapter.NewSDKClient(token); err == nil {
			if spritesAdapter, err := spritesadapter.New(client); err == nil {
				adapters = append(adapters, spritesAdapter)
			}
		}
	}

	// Runpod: available if RUNPOD_API_KEY is set — the same
	// env-var-is-the-whole-condition shape as E2B (pure-Go HTTP
	// client, no binary to probe), with constructor errors
	// checked for the same reason.
	if key := os.Getenv("RUNPOD_API_KEY"); key != "" {
		if client, err := runpod.NewHTTPClient(key); err == nil {
			if rpAdapter, err := runpod.New(client); err == nil {
				adapters = append(adapters, rpAdapter)
			}
		}
	}

	// Modal: available if credentials are configured (the
	// MODAL_TOKEN_ID/MODAL_TOKEN_SECRET pair or ~/.modal.toml).
	// There is no binary to probe -- the SDK is compiled in --
	// so the credential check is the whole discovery condition.
	// Errors are checked the same way e2b's are above: dropping
	// an adapter silently is how ssh went missing, and the
	// discover tests pin this exact shape.
	if modaladapter.CredentialsConfigured() {
		if client, err := modaladapter.NewSDKClient(); err == nil {
			if adapter, err := modaladapter.New(client); err == nil {
				adapters = append(adapters, adapter)
			}
		}
	}

	// exe.dev: available if EXE_DEV_API_KEY is set — a token minted
	// with `ssh exe.dev ssh-key generate-api-key`. Same shape and
	// same reasoning as e2b above: the env var is the whole
	// discovery condition, constructor errors are checked rather
	// than swallowed, and the discover tests pin the outcome.
	if key := os.Getenv("EXE_DEV_API_KEY"); key != "" {
		if client, err := exedev.NewHTTPClient(key); err == nil {
			if exeAdapter, err := exedev.New(client); err == nil {
				adapters = append(adapters, exeAdapter)
			}
		}
	}

	return adapters
}

// defaultDBPath resolves the pod state database under the XDG data
// dir (honoring XDG_DATA_HOME) so isolated environments — CI, the
// conformance harness, tests — redirect state without touching the
// developer's real data.
func defaultDBPath() (string, error) {
	dataDir, err := xdg.DataDir("pod")
	if err != nil {
		return "", fmt.Errorf("data dir: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return filepath.Join(dataDir, "pods.db"), nil
}
