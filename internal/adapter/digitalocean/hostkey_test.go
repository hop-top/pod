package digitalocean

import (
	"context"
	"errors"
	poddomain "hop.top/pod/internal/domain"
	"os"
	"testing"
)

// TestMain redirects pod state so no test writes the real
// known_hosts directory.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "pod-state-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func hostKeyConnect(t *testing.T) string {
	t.Helper()
	a := New(WithRunner(&connFake{stdout: "203.0.113.7"}))
	conn, err := a.Connect(context.Background(), "vm-1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.SSHConfig()
	if cfg.HostKeyPolicy != "accept-new" || cfg.HostKeyAlias != "digitalocean-vm-1" || cfg.KnownHostsFile == "" {
		t.Fatalf("host key pinning missing: %+v", cfg)
	}
	if _, err := os.Stat(cfg.KnownHostsFile); err != nil {
		t.Fatalf("known_hosts file: %v", err)
	}
	return cfg.KnownHostsFile
}

func TestConnect_PinsHostKeyPerInstance(t *testing.T) { hostKeyConnect(t) }

func TestDestroy_ForgetsPinnedHostKeys(t *testing.T) {
	kh := hostKeyConnect(t)
	if err := New(WithRunner(&connFake{})).Destroy(context.Background(), "vm-1", destroyOpts()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kh); !os.IsNotExist(err) {
		t.Errorf("known_hosts survives destroy: %v", err)
	}
}

func TestDestroy_FailureKeepsPinnedHostKeys(t *testing.T) {
	kh := hostKeyConnect(t)
	err := New(WithRunner(&connFake{err: errors.New("x")})).Destroy(context.Background(), "vm-1", destroyOpts())
	if err == nil {
		t.Fatal("destroy error swallowed")
	}
	if _, err := os.Stat(kh); err != nil {
		t.Errorf("pin removed though the VM still exists: %v", err)
	}
}

var _ = errors.New

func destroyOpts() poddomain.DestroyOpts { return poddomain.DestroyOpts{} }
