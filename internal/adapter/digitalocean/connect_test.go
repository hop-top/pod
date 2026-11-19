package digitalocean

import (
	"context"
	"errors"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

type connFake struct {
	calls  [][]string
	stdout string
	err    error
}

func (f *connFake) Run(
	_ context.Context, name string, args ...string,
) (string, string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return f.stdout, "denied", f.err
}

func (f *connFake) line(i int) string { return strings.Join(f.calls[i], " ") }

func TestConnect_ResolvesAddress(t *testing.T) {
	f := &connFake{stdout: "203.0.113.7\n"}
	conn, err := New(WithRunner(f)).Connect(context.Background(), "4242")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn == nil {
		t.Fatal("Connect returned nil connector")
	}
	cfg := conn.SSHConfig()
	if cfg == nil || cfg.Host != "203.0.113.7" || cfg.User != "root" || cfg.Port != 22 {
		t.Fatalf("cfg = %+v", cfg)
	}
	if !poddomain.CanForward(conn) {
		t.Error("CanForward = false")
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %d; want exactly the address lookup", len(f.calls))
	}
	l := f.line(0)
	for _, w := range []string{"doctl compute droplet get 4242", "PublicIPv4", "--no-header"} {
		if !strings.Contains(l, w) {
			t.Errorf("lookup %q missing %q", l, w)
		}
	}
}

func TestConnect_OverridesUserAndKey(t *testing.T) {
	f := &connFake{stdout: "203.0.113.7\n"}
	ctx := poddomain.WithOverrides(context.Background(), map[string]any{
		"do.ssh_user": "admin", "do.ssh_key": "/k/id",
	})
	conn, err := New(WithRunner(f)).Connect(ctx, "4242")
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.SSHConfig()
	if cfg.User != "admin" || cfg.KeyPath != "/k/id" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestConnect_NoAddressIsError(t *testing.T) {
	f := &connFake{stdout: "None\n"}
	conn, err := New(WithRunner(f)).Connect(context.Background(), "4242")
	if err == nil || conn != nil {
		t.Fatalf("conn=%v err=%v; want nil conn + error", conn, err)
	}
}

func TestConnect_LookupErrorPropagates(t *testing.T) {
	f := &connFake{err: errors.New("exit 1")}
	conn, err := New(WithRunner(f)).Connect(context.Background(), "4242")
	if err == nil || conn != nil {
		t.Fatalf("conn=%v err=%v", conn, err)
	}
	if !strings.Contains(err.Error(), "denied") {
		t.Errorf("stderr dropped: %v", err)
	}
}

func TestConnect_FlagLikeIDRefused(t *testing.T) {
	f := &connFake{}
	if _, err := New(WithRunner(f)).Connect(context.Background(), "--evil"); err == nil {
		t.Fatal("flag-like id accepted")
	}
	if len(f.calls) != 0 {
		t.Errorf("provider CLI ran: %v", f.calls)
	}
}
