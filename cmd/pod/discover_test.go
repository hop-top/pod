package main

import (
	"os"
	"path/filepath"
	"testing"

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
	"hop.top/pod/internal/domain"
)

// TestConstructAdaptersAsDiscoverDoes constructs every adapter with the
// exact arguments discoverAdapters passes, and asserts each reports its
// provider without panicking.
//
// This is the seam where installing an unrelated binary changes
// behaviour: discoverAdapters probes PATH, so a constructor is only
// reached once its CLI exists on the machine. Adapter packages are
// otherwise tested through injected fake runners, which never exercise
// the construction path cmd/pod actually uses — so a nil-Option crash
// in daytona.New shipped green and took down every pod verb the moment
// a daytona binary appeared.
//
// Keep this table in step with discoverAdapters.
func TestConstructAdaptersAsDiscoverDoes(t *testing.T) {
	cases := []struct {
		name string
		// build mirrors one discoverAdapters call site verbatim,
		// including the nil arguments it passes.
		build func() domain.Adapter
		want  domain.PodProvider
	}{
		{"mock", func() domain.Adapter { return mock.New(nil, nil) }, domain.ProviderMock},
		{"skypilot", func() domain.Adapter { return skypilot.New(nil) }, domain.ProviderSkyPilot},
		{"daytona", func() domain.Adapter { return daytona.New(nil) }, domain.ProviderDaytona},
		{"docker", func() domain.Adapter { return dockeradapter.New() }, domain.ProviderDocker},
		{"digitalocean", func() domain.Adapter { return digitalocean.New() }, domain.ProviderDigitalOcean},
		{"hetzner", func() domain.Adapter { return hetzner.New() }, domain.ProviderHetzner},
		{"gcloud", func() domain.Adapter { return gcloud.New() }, domain.ProviderGCP},
		{"aws", func() domain.Adapter { return aws.New() }, domain.ProviderAWS},
		{"openshell", func() domain.Adapter { return openshell.New(nil) }, domain.ProviderOpenShell},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A panic here fails the test by itself; naming it
			// keeps the report readable when it does.
			a := tc.build()
			if a == nil {
				t.Fatal("constructor returned nil adapter")
			}
			if got := a.Provider(); got != tc.want {
				t.Fatalf("Provider() = %v, want %v", got, tc.want)
			}
		})
	}

	// e2b construction chains two error-returning constructors:
	// NewHTTPClient rejects an empty key and New rejects a nil
	// client. discoverAdapters only reaches them with a non-empty
	// key, so mirror that with a dummy one and assert the chain
	// cannot fail on the shape discovery actually uses.
	t.Run("e2b", func(t *testing.T) {
		client, err := e2b.NewHTTPClient("dummy-key")
		if err != nil {
			t.Fatalf("e2b.NewHTTPClient: %v", err)
		}
		a, err := e2b.New(client)
		if err != nil {
			t.Fatalf("e2b.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderE2B {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderE2B)
		}
	})

	// runloop chains the same two error-returning constructors as
	// e2b, guarded the same way (non-empty RUNLOOP_API_KEY), so
	// mirror the same dummy-key construction.
	t.Run("runloop", func(t *testing.T) {
		client, err := runloop.NewHTTPClient("dummy-key")
		if err != nil {
			t.Fatalf("runloop.NewHTTPClient: %v", err)
		}
		a, err := runloop.New(client)
		if err != nil {
			t.Fatalf("runloop.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderRunloop {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderRunloop)
		}
	})

	// sprites chains two error-returning constructors the same way
	// e2b does: NewSDKClient rejects an empty token and New rejects
	// a nil client. discoverAdapters only reaches them with a
	// non-empty token, so mirror that with a dummy one and assert
	// the chain cannot fail on the shape discovery actually uses.
	t.Run("sprites", func(t *testing.T) {
		client, err := spritesadapter.NewSDKClient("dummy-token")
		if err != nil {
			t.Fatalf("sprites.NewSDKClient: %v", err)
		}
		a, err := spritesadapter.New(client)
		if err != nil {
			t.Fatalf("sprites.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderSprites {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderSprites)
		}
	})

	// runpod chains the same two error-returning constructors as
	// e2b and is discovered the same way (env var, no binary):
	// mirror the discovery shape with a dummy key and assert the
	// chain cannot fail on it.
	t.Run("runpod", func(t *testing.T) {
		client, err := runpod.NewHTTPClient("dummy-key")
		if err != nil {
			t.Fatalf("runpod.NewHTTPClient: %v", err)
		}
		a, err := runpod.New(client)
		if err != nil {
			t.Fatalf("runpod.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderRunpod {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderRunpod)
		}
	})

	// modal construction chains two error-returning constructors the
	// same way e2b does: NewSDKClient reads ambient config (lazily,
	// without dialing) and New rejects a nil client. discoverAdapters
	// only reaches them once credentials are configured, so mirror
	// that with dummy env tokens and a scrubbed HOME, and assert the
	// chain cannot fail on the shape discovery actually uses.
	t.Run("modal", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("MODAL_TOKEN_ID", "ak-dummy")
		t.Setenv("MODAL_TOKEN_SECRET", "as-dummy")
		client, err := modaladapter.NewSDKClient()
		if err != nil {
			t.Fatalf("modal.NewSDKClient: %v", err)
		}
		a, err := modaladapter.New(client)
		if err != nil {
			t.Fatalf("modal.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderModal {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderModal)
		}
	})

	// exedev chains the same two error-returning constructors as
	// e2b and is discovered the same way (env var, no binary):
	// mirror the discovery shape with a dummy token and assert the
	// chain cannot fail on it.
	t.Run("exedev", func(t *testing.T) {
		client, err := exedev.NewHTTPClient("dummy-token")
		if err != nil {
			t.Fatalf("exedev.NewHTTPClient: %v", err)
		}
		a, err := exedev.New(client)
		if err != nil {
			t.Fatalf("exedev.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderExeDev {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderExeDev)
		}
	})

	// sshonly is the one constructor returning an error, and the one
	// that needs a real collaborator: New rejects a nil pinger, so
	// passing nil dropped ssh from the registry entirely while
	// `pod adapter list` still advertised it as built-in.
	t.Run("sshonly", func(t *testing.T) {
		a, err := sshonly.New(nil, &sshonly.TCPPinger{})
		if err != nil {
			t.Fatalf("sshonly.New: %v", err)
		}
		if got := a.Provider(); got != domain.ProviderSSH {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderSSH)
		}
	})
}

// TestAdapterConstructorsSkipNilOptions pins the specific defect behind
// 044592d: a variadic New(opts ...Option) that calls every element
// crashes on New(nil), because nil binds as a single nil Option rather
// than an empty slice.
//
// Only daytona and skypilot are reached this way from discoverAdapters
// today, but every adapter here takes ...Option and any of them is one
// added nil at a call site away from the same panic. Asserting the
// whole family keeps the guard from being a daytona-only accident.
func TestAdapterConstructorsSkipNilOptions(t *testing.T) {
	t.Run("daytona", func(t *testing.T) {
		if got := daytona.New(nil).Provider(); got != domain.ProviderDaytona {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderDaytona)
		}
	})
	t.Run("aws", func(t *testing.T) {
		if got := aws.New(nil).Provider(); got != domain.ProviderAWS {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderAWS)
		}
	})
	t.Run("digitalocean", func(t *testing.T) {
		if got := digitalocean.New(nil).Provider(); got != domain.ProviderDigitalOcean {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderDigitalOcean)
		}
	})
	t.Run("docker", func(t *testing.T) {
		if got := dockeradapter.New(nil).Provider(); got != domain.ProviderDocker {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderDocker)
		}
	})
	t.Run("gcloud", func(t *testing.T) {
		if got := gcloud.New(nil).Provider(); got != domain.ProviderGCP {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderGCP)
		}
	})
	t.Run("hetzner", func(t *testing.T) {
		if got := hetzner.New(nil).Provider(); got != domain.ProviderHetzner {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderHetzner)
		}
	})
	t.Run("openshell", func(t *testing.T) {
		if got := openshell.New(nil).Provider(); got != domain.ProviderOpenShell {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderOpenShell)
		}
	})
	t.Run("skypilot", func(t *testing.T) {
		if got := skypilot.New(nil, nil).Provider(); got != domain.ProviderSkyPilot {
			t.Fatalf("Provider() = %v, want %v", got, domain.ProviderSkyPilot)
		}
	})
}

// TestDiscoverAdaptersAlwaysRegistersBuiltins pins the outcome rather
// than the constructors: whatever is or is not on PATH, the two
// adapters cmd/pod documents as always available must actually be in
// the registry.
//
// The per-constructor tests above would all have passed while
// `pod create --provider ssh` failed with "no adapter for provider",
// because the defect was not in sshonly.New -- it correctly rejected a
// nil pinger -- but in discoverAdapters swallowing that error. Assert
// what the user gets.
func TestDiscoverAdaptersAlwaysRegistersBuiltins(t *testing.T) {
	got := make(map[domain.PodProvider]bool)
	for _, a := range discoverAdapters() {
		got[a.Provider()] = true
	}
	for _, want := range []domain.PodProvider{domain.ProviderMock, domain.ProviderSSH} {
		if !got[want] {
			t.Errorf("discoverAdapters() omitted always-available provider %v", want)
		}
	}
}

// TestDiscoverAdaptersE2BFollowsAPIKey pins the outcome for e2b the
// same way: E2B_API_KEY set means the adapter is in the registry,
// unset means it is not. The env var is the whole discovery
// condition — there is no binary to probe — so this is the seam
// where a silently dropped constructor error would make `pod create
// --provider e2b` fail with "no adapter for provider" while the key
// is demonstrably present.
func TestDiscoverAdaptersE2BFollowsAPIKey(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderE2B {
				return true
			}
		}
		return false
	}

	t.Run("key set registers e2b", func(t *testing.T) {
		t.Setenv("E2B_API_KEY", "dummy-key")
		if !registered() {
			t.Error("discoverAdapters() omitted e2b with E2B_API_KEY set")
		}
	})

	t.Run("key unset omits e2b", func(t *testing.T) {
		// t.Setenv restores the original value afterwards; empty
		// is what discoverAdapters treats as unset.
		t.Setenv("E2B_API_KEY", "")
		if registered() {
			t.Error("discoverAdapters() registered e2b without E2B_API_KEY")
		}
	})
}

// TestDiscoverAdaptersRunloopFollowsAPIKey pins the same outcome
// for runloop: RUNLOOP_API_KEY set means the adapter is in the
// registry, unset means it is not. Same seam as e2b — the env var
// is the whole discovery condition, and a silently dropped
// constructor error (or a dropped append) would make `pod create
// --provider runloop` fail with "no adapter for provider" while
// the key is demonstrably present.
func TestDiscoverAdaptersRunloopFollowsAPIKey(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderRunloop {
				return true
			}
		}
		return false
	}

	t.Run("key set registers runloop", func(t *testing.T) {
		t.Setenv("RUNLOOP_API_KEY", "dummy-key")
		if !registered() {
			t.Error("discoverAdapters() omitted runloop with RUNLOOP_API_KEY set")
		}
	})

	t.Run("key unset omits runloop", func(t *testing.T) {
		t.Setenv("RUNLOOP_API_KEY", "")
		if registered() {
			t.Error("discoverAdapters() registered runloop without RUNLOOP_API_KEY")
		}
	})
}

// TestDiscoverAdaptersSpritesFollowsToken pins the outcome for
// sprites exactly as the e2b test above does: SPRITE_TOKEN set
// means the adapter is in the registry, unset means it is not.
// The env var is the whole discovery condition — there is no
// binary to probe — so this is the seam where a silently dropped
// constructor error would make `pod create --provider sprites`
// fail with "no adapter for provider" while the token is
// demonstrably present.
func TestDiscoverAdaptersSpritesFollowsToken(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderSprites {
				return true
			}
		}
		return false
	}

	t.Run("token set registers sprites", func(t *testing.T) {
		t.Setenv("SPRITE_TOKEN", "dummy-token")
		if !registered() {
			t.Error("discoverAdapters() omitted sprites with SPRITE_TOKEN set")
		}
	})

	t.Run("token unset omits sprites", func(t *testing.T) {
		// t.Setenv restores the original value afterwards; empty
		// is what discoverAdapters treats as unset.
		t.Setenv("SPRITE_TOKEN", "")
		if registered() {
			t.Error("discoverAdapters() registered sprites without SPRITE_TOKEN")
		}
	})
}

// TestDiscoverAdaptersRunpodFollowsAPIKey pins the outcome for
// runpod exactly as the e2b test above does: RUNPOD_API_KEY set
// means the adapter is in the registry, unset means it is not.
// The env var is the whole discovery condition — no binary to
// probe — so this is the seam where a silently dropped
// constructor error would make `pod create --provider runpod`
// fail with "no adapter for provider" while the key is
// demonstrably present.
func TestDiscoverAdaptersRunpodFollowsAPIKey(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderRunpod {
				return true
			}
		}
		return false
	}

	t.Run("key set registers runpod", func(t *testing.T) {
		t.Setenv("RUNPOD_API_KEY", "dummy-key")
		if !registered() {
			t.Error("discoverAdapters() omitted runpod with RUNPOD_API_KEY set")
		}
	})

	t.Run("key unset omits runpod", func(t *testing.T) {
		t.Setenv("RUNPOD_API_KEY", "")
		if registered() {
			t.Error("discoverAdapters() registered runpod without RUNPOD_API_KEY")
		}
	})
}

// TestDiscoverAdaptersModalFollowsCredentials pins the outcome for
// modal the way the e2b test does: credentials configured means the
// adapter is in the registry, unconfigured means it is not. There is
// no binary to probe -- the SDK is compiled in -- so the credential
// check is the whole discovery condition, and this is the seam where
// a silently dropped constructor error would make `pod create
// --provider modal` fail with "no adapter for provider" while the
// token is demonstrably present.
func TestDiscoverAdaptersModalFollowsCredentials(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderModal {
				return true
			}
		}
		return false
	}

	// HOME is scrubbed in every subtest so a developer's real
	// ~/.modal.toml cannot flip an outcome either way.
	t.Run("env tokens register modal", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("MODAL_TOKEN_ID", "ak-dummy")
		t.Setenv("MODAL_TOKEN_SECRET", "as-dummy")
		if !registered() {
			t.Error("discoverAdapters() omitted modal with token env vars set")
		}
	})

	t.Run("modal.toml registers modal", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("MODAL_TOKEN_ID", "")
		t.Setenv("MODAL_TOKEN_SECRET", "")
		if err := os.WriteFile(
			filepath.Join(home, ".modal.toml"),
			[]byte("[default]\ntoken_id = \"ak-dummy\"\ntoken_secret = \"as-dummy\"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		if !registered() {
			t.Error("discoverAdapters() omitted modal with ~/.modal.toml present")
		}
	})

	t.Run("no credentials omit modal", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("MODAL_TOKEN_ID", "")
		t.Setenv("MODAL_TOKEN_SECRET", "")
		if registered() {
			t.Error("discoverAdapters() registered modal without credentials")
		}
	})
}

// TestDiscoverAdaptersExeDevFollowsAPIKey pins the outcome for
// exedev exactly as the e2b test above does: EXE_DEV_API_KEY set
// means the adapter is in the registry, unset means it is not.
// The env var is the whole discovery condition — no binary to
// probe — so this is the seam where a silently dropped
// constructor error would make `pod create --provider exedev`
// fail with "no adapter for provider" while the key is
// demonstrably present.
func TestDiscoverAdaptersExeDevFollowsAPIKey(t *testing.T) {
	registered := func() bool {
		for _, a := range discoverAdapters() {
			if a.Provider() == domain.ProviderExeDev {
				return true
			}
		}
		return false
	}

	t.Run("key set registers exedev", func(t *testing.T) {
		t.Setenv("EXE_DEV_API_KEY", "dummy-token")
		if !registered() {
			t.Error("discoverAdapters() omitted exedev with EXE_DEV_API_KEY set")
		}
	})

	t.Run("key unset omits exedev", func(t *testing.T) {
		// t.Setenv restores the original value afterwards; empty
		// is what discoverAdapters treats as unset.
		t.Setenv("EXE_DEV_API_KEY", "")
		if registered() {
			t.Error("discoverAdapters() registered exedev without EXE_DEV_API_KEY")
		}
	})
}
