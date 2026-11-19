package sshonly

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// fakePinger returns a configurable error (nil = reachable).
type fakePinger struct {
	err      error
	lastHost string
	lastPort int
}

func (f *fakePinger) Ping(
	_ context.Context, host string, port int,
) error {
	f.lastHost = host
	f.lastPort = port
	return f.err
}

func mustNew(t *testing.T, pinger Pinger) *Adapter {
	t.Helper()
	a, err := New(nil, pinger)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

func validSpec() poddomain.PodSpec {
	return poddomain.PodSpec{
		Provider: poddomain.ProviderSSH,
		Name:     "my-box",
		Overrides: map[string]any{
			"ssh.host": "10.0.0.1",
			"ssh.port": 2222,
			"ssh.user": "deploy",
			"ssh.key":  "/home/deploy/.ssh/id_ed25519",
		},
	}
}

func TestCreate(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	pod, conn, err := a.Create(context.Background(), validSpec())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pod == nil {
		t.Fatal("expected pod, got nil")
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf(
			"status = %v, want %v",
			pod.Status, poddomain.StatusRunning,
		)
	}
	if pod.Name != "my-box" {
		t.Errorf("name = %q, want %q", pod.Name, "my-box")
	}

	// Pinger should have been called with correct args.
	if p.lastHost != "10.0.0.1" {
		t.Errorf("host = %q, want %q", p.lastHost, "10.0.0.1")
	}
	if p.lastPort != 2222 {
		t.Errorf("port = %d, want %d", p.lastPort, 2222)
	}

	// Connector must have SSHConfig.
	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("expected SSHConfig, got nil")
	}
	if cfg.Host != "10.0.0.1" {
		t.Errorf("cfg.Host = %q, want %q", cfg.Host, "10.0.0.1")
	}
	if cfg.Port != 2222 {
		t.Errorf("cfg.Port = %d, want %d", cfg.Port, 2222)
	}
	if cfg.User != "deploy" {
		t.Errorf("cfg.User = %q, want %q", cfg.User, "deploy")
	}
	if cfg.KeyPath != "/home/deploy/.ssh/id_ed25519" {
		t.Errorf("cfg.KeyPath = %q", cfg.KeyPath)
	}
}

func TestCreateDefaults(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	spec := poddomain.PodSpec{
		Provider: poddomain.ProviderSSH,
		Overrides: map[string]any{
			"ssh.host": "192.168.1.1",
		},
	}

	pod, conn, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Default port=22, user=root, no key.
	cfg := conn.SSHConfig()
	if cfg.Port != 22 {
		t.Errorf("port = %d, want 22", cfg.Port)
	}
	if cfg.User != "root" {
		t.Errorf("user = %q, want root", cfg.User)
	}
	if cfg.KeyPath != "" {
		t.Errorf("key = %q, want empty", cfg.KeyPath)
	}

	// Name should fall back to ID.
	if pod.Name != pod.ID {
		t.Errorf(
			"name = %q, want id %q", pod.Name, pod.ID,
		)
	}
}

func TestCreateMissingHost(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	spec := poddomain.PodSpec{
		Provider:  poddomain.ProviderSSH,
		Overrides: map[string]any{},
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil {
		t.Fatal("expected error for missing ssh.host")
	}
}

func TestCreateNilOverrides(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	spec := poddomain.PodSpec{Provider: poddomain.ProviderSSH}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil {
		t.Fatal("expected error for nil overrides")
	}
}

func TestStartReachable(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	pod, _, err := a.Create(context.Background(), validSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	conn, err := a.Start(context.Background(), pod.ID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if conn == nil {
		t.Fatal("expected connector, got nil")
	}
}

func TestStartUnreachable(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	pod, _, err := a.Create(context.Background(), validSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	p.err = errors.New("connection refused")
	_, err = a.Start(context.Background(), pod.ID)
	if err == nil {
		t.Fatal("expected error for unreachable host")
	}
}

func TestStartNotFound(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	_, err := a.Start(context.Background(), "nope")
	if err == nil {
		t.Fatal("expected error for unknown pod")
	}
}

func TestStop(t *testing.T) {
	a := mustNew(t, &fakePinger{})
	if err := a.Stop(context.Background(), "any"); err != nil {
		t.Fatalf("stop should be advisory: %v", err)
	}
}

func TestDestroy(t *testing.T) {
	a := mustNew(t, &fakePinger{})
	err := a.Destroy(
		context.Background(), "any", poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("destroy should be no-op: %v", err)
	}
}

func TestConnect(t *testing.T) {
	p := &fakePinger{}
	a := mustNew(t, p)

	pod, _, err := a.Create(context.Background(), validSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	conn, err := a.Connect(context.Background(), pod.ID)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("expected SSHConfig, got nil")
	}
	if cfg.Host != "10.0.0.1" {
		t.Errorf("host = %q, want 10.0.0.1", cfg.Host)
	}
	if cfg.Port != 2222 {
		t.Errorf("port = %d, want 2222", cfg.Port)
	}
	if cfg.User != "deploy" {
		t.Errorf("user = %q, want deploy", cfg.User)
	}
}

func TestConnectNotFound(t *testing.T) {
	a := mustNew(t, &fakePinger{})
	_, err := a.Connect(context.Background(), "nope")
	if err == nil {
		t.Fatal("expected error for unknown pod")
	}
}

func TestProviderSSH(t *testing.T) {
	a := mustNew(t, &fakePinger{})
	if a.Provider() != poddomain.ProviderSSH {
		t.Errorf(
			"provider = %v, want %v",
			a.Provider(), poddomain.ProviderSSH,
		)
	}
}

func TestNew_NilPinger(t *testing.T) {
	_, err := New(nil, nil)
	if err == nil {
		t.Fatal("expected error for nil pinger")
	}
}

// TestConnectorDeclaresForwarding pins the capability the display
// stack gates on: `ssh -L` is a real local forward.
func TestConnectorDeclaresForwarding(t *testing.T) {
	a := mustNew(t, &fakePinger{})
	pod, _, err := a.Create(context.Background(), validSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	conn, err := a.Connect(context.Background(), pod.ID)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false; ssh -L forwards")
	}
}

// sshonly is the user's own machine: no host-key override at the
// connector, and the SSHConfig consumers (tmux, sync, forward,
// ssh_config entries) derive none either, so the user's normal
// known_hosts and StrictHostKeyChecking policy apply.
func TestUserOwnedHostKeepsNormalHostKeyPolicy(t *testing.T) {
	f := &fakeRunnerHK{}
	conn := newSSHConnector(poddomain.SSHConfig{
		Host: "box", Port: 22, User: "me",
	}, f)
	_, _, _ = conn.Exec(context.Background(), "true")
	_ = conn.Upload(context.Background(), "/l", "/r")
	_ = conn.Download(context.Background(), "/r", "/l")
	_, _ = conn.Forward(context.Background(), 1, 2)
	time.Sleep(50 * time.Millisecond) // Forward runs ssh in a goroutine
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 4 {
		t.Fatalf("calls = %v", f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "HostKeyChecking") || strings.Contains(c, "UserKnownHostsFile") ||
			strings.Contains(c, "/dev/null") {
			t.Errorf("host-key override in %q", c)
		}
	}
	if got := conn.SSHConfig().HostKeyArgs(); len(got) != 0 {
		t.Errorf("SSHConfig.HostKeyArgs = %v, want none", got)
	}
}

type fakeRunnerHK struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeRunnerHK) Run(_ context.Context, name string, args ...string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return "", "", nil
}
