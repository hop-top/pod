package sshconn

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

type rec struct{ calls [][]string }

func (r *rec) Run(_ context.Context, name string, args ...string) (string, string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return "out", "", nil
}

func mustNew(t *testing.T, cfg poddomain.SSHConfig, r Runner) *Connector {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	c, err := New("aws", "i-1", cfg, r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func line(r *rec, i int) string { return strings.Join(r.calls[i], " ") }

func TestExecUserAndKey(t *testing.T) {
	r := &rec{}
	c := mustNew(t, poddomain.SSHConfig{Host: "1.2.3.4", User: "ubuntu", KeyPath: "/k"}, r)
	if _, _, err := c.Exec(context.Background(), "id"); err != nil {
		t.Fatal(err)
	}
	l := line(r, 0)
	for _, w := range []string{"ssh ", "-p 22", "-i /k", "ubuntu@1.2.3.4 id"} {
		if !strings.Contains(l, w) {
			t.Errorf("missing %q in %s", w, l)
		}
	}
}

func TestProxyAndAliasPropagate(t *testing.T) {
	r := &rec{}
	c := mustNew(t, poddomain.SSHConfig{Host: "alias", ProxyCommand: "nc %h 9"}, r)
	_, _, _ = c.Exec(context.Background(), "id")
	_ = c.Upload(context.Background(), "/l", "/r")
	_ = c.Download(context.Background(), "/r", "/l")
	for i := range r.calls {
		l := line(r, i)
		if !strings.Contains(l, "ProxyCommand=nc %h 9") {
			t.Errorf("no proxy: %s", l)
		}
		if strings.Contains(l, "@") {
			t.Errorf("alias has @: %s", l)
		}
	}
	if !strings.HasSuffix(line(r, 1), "/l alias:/r") {
		t.Errorf("upload: %s", line(r, 1))
	}
}

func TestForwardArgs(t *testing.T) {
	r := &rec{}
	c := mustNew(t, poddomain.SSHConfig{Host: "h", User: "u"}, r)
	cl, err := c.Forward(context.Background(), 8080, 80)
	if err != nil {
		t.Fatal(err)
	}
	_ = cl.Close()
	if !c.CanForward() {
		t.Error("CanForward false")
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"ec2-1.compute.aws.com\t1.2.3.4\n": "ec2-1.compute.aws.com",
		"None\t1.2.3.4":                    "1.2.3.4",
		"None None":                        "",
		"":                                 "",
		"  5.6.7.8\n":                      "5.6.7.8",
	} {
		if got := Address(in); got != want {
			t.Errorf("Address(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestValidID(t *testing.T) {
	if ValidID("i-0abc") != nil || ValidID("web-1") != nil {
		t.Error("good ids rejected")
	}
	for _, bad := range []string{"", "--x", "a b"} {
		if ValidID(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestHostKeysPinnedPerInstance(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	r := &rec{}
	c, err := New("aws", "i-1", poddomain.SSHConfig{Host: "1.2.3.4", User: "u"}, r)
	if err != nil {
		t.Fatal(err)
	}
	cfg := c.SSHConfig()
	if cfg.KnownHostsFile == "" || cfg.HostKeyPolicy != "accept-new" || cfg.HostKeyAlias != "aws-i-1" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if !strings.HasPrefix(cfg.KnownHostsFile, state) || !strings.HasSuffix(cfg.KnownHostsFile, "aws-i-1") {
		t.Errorf("known hosts path = %q", cfg.KnownHostsFile)
	}
	fi, err := os.Stat(cfg.KnownHostsFile)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", fi, err)
	}
	di, err := os.Stat(filepath.Dir(cfg.KnownHostsFile))
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("dir: %v %v", di, err)
	}
	_, _, _ = c.Exec(context.Background(), "id")
	_ = c.Upload(context.Background(), "/l", "/r")
	_ = c.Download(context.Background(), "/r", "/l")
	cl, _ := c.Forward(context.Background(), 1, 2)
	_ = cl.Close()
	for i := range r.calls {
		l := line(r, i)
		for _, w := range []string{
			"StrictHostKeyChecking=accept-new",
			"UserKnownHostsFile=" + cfg.KnownHostsFile,
			"HostKeyAlias=aws-i-1",
		} {
			if !strings.Contains(l, w) {
				t.Errorf("call %d lacks %q: %s", i, w, l)
			}
		}
		if strings.Contains(l, "/dev/null") || strings.Contains(l, "StrictHostKeyChecking=no") {
			t.Errorf("call %d lax: %s", i, l)
		}
	}
}

func TestHostKeyFilesAreSeparatePerProviderAndInstance(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a, _ := New("aws", "i-1", poddomain.SSHConfig{Host: "h"}, &rec{})
	b, _ := New("aws", "i-2", poddomain.SSHConfig{Host: "h"}, &rec{})
	c, _ := New("hetzner", "i-1", poddomain.SSHConfig{Host: "h"}, &rec{})
	seen := map[string]bool{}
	for _, x := range []*Connector{a, b, c} {
		seen[x.SSHConfig().KnownHostsFile] = true
	}
	if len(seen) != 3 {
		t.Errorf("files collide: %v", seen)
	}
}

func TestForgetHostKeys(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	c, _ := New("aws", "i-1", poddomain.SSHConfig{Host: "h"}, &rec{})
	p := c.SSHConfig().KnownHostsFile
	if err := os.WriteFile(p+".old", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ForgetHostKeys("aws", "i-1"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p, p + ".old"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s survives: %v", f, err)
		}
	}
	if err := ForgetHostKeys("aws", "i-1"); err != nil {
		t.Errorf("second forget: %v", err)
	}
	if err := ForgetHostKeys("aws", "../x"); err == nil {
		t.Error("traversal id accepted")
	}
}

func TestValidIDRejectsPathChars(t *testing.T) {
	for _, bad := range []string{"../x", "a/b", ".hidden/", "a\\b"} {
		if ValidID(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidIDAllowsUnderscore(t *testing.T) {
	if err := ValidID("dbx_31abc"); err != nil {
		t.Errorf("provider id with underscore rejected: %v", err)
	}
	if ValidID("_x") == nil {
		t.Error("leading underscore accepted")
	}
}

func TestPinAppliesPerInstanceHostKeyConfig(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	cfg, err := Pin("runpod", "p1", poddomain.SSHConfig{Host: "h", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(state, "pod", "ssh", "known_hosts", "runpod-p1")
	if cfg.KnownHostsFile != want || cfg.HostKeyPolicy != "accept-new" ||
		cfg.HostKeyAlias != "runpod-p1" {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Host != "h" || cfg.User != "u" {
		t.Errorf("Pin dropped fields: %+v", cfg)
	}
	fi, err := os.Stat(want)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pin file: %v %v", fi, err)
	}
	if _, err := Pin("runpod", "../x", poddomain.SSHConfig{}); err == nil {
		t.Error("path-escaping id accepted")
	}
}

func TestWrapHostKeyErrorNamesPinFile(t *testing.T) {
	cfg := poddomain.SSHConfig{KnownHostsFile: "/s/kh/exedev-vm1"}
	base := errors.New("exit status 255")
	for _, stderr := range []string{
		"@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@\nHost key verification failed.",
		"Host key verification failed.",
	} {
		err := WrapHostKeyError(cfg, stderr, base)
		var hk *HostKeyError
		if !errors.As(err, &hk) || hk.File != cfg.KnownHostsFile {
			t.Fatalf("stderr %q: err = %v", stderr, err)
		}
		if !strings.Contains(err.Error(), "/s/kh/exedev-vm1") ||
			!errors.Is(err, base) {
			t.Errorf("message/unwrap: %v", err)
		}
	}
	// inverse direction: unrelated failures, nil and unpinned pass through.
	if got := WrapHostKeyError(cfg, "Permission denied", base); got != base {
		t.Errorf("unrelated error rewrapped: %v", got)
	}
	if WrapHostKeyError(cfg, "Host key verification failed.", nil) != nil {
		t.Error("nil error wrapped")
	}
	if got := WrapHostKeyError(poddomain.SSHConfig{}, "Host key verification failed.", base); got != base {
		t.Errorf("unpinned cfg wrapped: %v", got)
	}
}
