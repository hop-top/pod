package modal

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// scrubCredentials points HOME at an empty temp dir and clears
// the token env vars, so tests observe only what they set and a
// developer's real ~/.modal.toml cannot flip an outcome.
func scrubCredentials(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MODAL_TOKEN_ID", "")
	t.Setenv("MODAL_TOKEN_SECRET", "")
}

// TestToSDKParams pins the CreateParams -> SDK translation
// field by field; a dropped field here is a silently ignored
// user setting in production.
func TestToSDKParams(t *testing.T) {
	p := CreateParams{
		AppName:          "ignored-here",
		Image:            "ignored-here",
		GPU:              "T4:2",
		CPUCores:         2.5,
		MemoryMiB:        4096,
		Timeout:          time.Hour,
		IdleTimeout:      10 * time.Minute,
		Env:              map[string]string{"A": "b"},
		UnencryptedPorts: []int{6080},
		Tags:             map[string]string{"pod.name": "x"},
	}
	got := toSDKParams(p)
	if got.GPU != "T4:2" {
		t.Errorf("GPU = %q", got.GPU)
	}
	if got.CPU != 2.5 {
		t.Errorf("CPU = %v", got.CPU)
	}
	if got.MemoryMiB != 4096 {
		t.Errorf("MemoryMiB = %d", got.MemoryMiB)
	}
	if got.Timeout != time.Hour {
		t.Errorf("Timeout = %v", got.Timeout)
	}
	if got.IdleTimeout != 10*time.Minute {
		t.Errorf("IdleTimeout = %v", got.IdleTimeout)
	}
	if got.Env["A"] != "b" {
		t.Errorf("Env = %v", got.Env)
	}
	if len(got.UnencryptedPorts) != 1 ||
		got.UnencryptedPorts[0] != 6080 {
		t.Errorf(
			"UnencryptedPorts = %v", got.UnencryptedPorts,
		)
	}
	if got.Tags["pod.name"] != "x" {
		t.Errorf("Tags = %v", got.Tags)
	}
	// The sandbox entrypoint must stay empty so Modal's
	// default long-running entrypoint keeps it alive for exec.
	if len(got.Command) != 0 {
		t.Errorf("Command = %v, want empty", got.Command)
	}
	// Name must stay empty: it is unique per App on Modal's
	// side, and pod names ride on Tags instead.
	if got.Name != "" {
		t.Errorf("Name = %q, want empty", got.Name)
	}
}

// TestNewSDKClient_Constructs mirrors the construct chain
// discoverAdapters uses: with credentials shaped like discovery
// requires, construction must succeed without dialing.
func TestNewSDKClient_Constructs(t *testing.T) {
	scrubCredentials(t)
	t.Setenv("MODAL_TOKEN_ID", "ak-dummy")
	t.Setenv("MODAL_TOKEN_SECRET", "as-dummy")

	c, err := NewSDKClient()
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	if c == nil {
		t.Fatal("nil client")
	}
}

func TestCredentialsConfigured(t *testing.T) {
	t.Run("nothing configured", func(t *testing.T) {
		scrubCredentials(t)
		if CredentialsConfigured() {
			t.Error("configured with no credentials")
		}
	})

	t.Run("env pair", func(t *testing.T) {
		scrubCredentials(t)
		t.Setenv("MODAL_TOKEN_ID", "ak-x")
		t.Setenv("MODAL_TOKEN_SECRET", "as-x")
		if !CredentialsConfigured() {
			t.Error("env pair not detected")
		}
	})

	t.Run("partial env is not configured", func(t *testing.T) {
		scrubCredentials(t)
		t.Setenv("MODAL_TOKEN_ID", "ak-x")
		if CredentialsConfigured() {
			t.Error("half a token pair counted as configured")
		}
	})

	t.Run("modal.toml", func(t *testing.T) {
		scrubCredentials(t)
		home := os.Getenv("HOME")
		if err := os.WriteFile(
			filepath.Join(home, ".modal.toml"),
			[]byte("[default]\ntoken_id = \"ak-x\"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		if !CredentialsConfigured() {
			t.Error("~/.modal.toml not detected")
		}
	})
}
