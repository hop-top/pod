package ssh

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func pinnedCfg() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host: "1.2.3.4", User: "u", KnownHostsFile: "/s/kh dir/aws-i-1",
		HostKeyPolicy: "accept-new", HostKeyAlias: "aws-i-1",
	}
}

func wantPinned(t *testing.T, who string, args []string) {
	t.Helper()
	for _, w := range [][2]string{
		{"-o", "StrictHostKeyChecking=accept-new"},
		{"-o", "UserKnownHostsFile=/s/kh dir/aws-i-1"},
		{"-o", "HostKeyAlias=aws-i-1"},
	} {
		if !hasPair(args, w[0], w[1]) {
			t.Errorf("%s lacks %v: %v", who, w, args)
		}
	}
	for _, a := range args {
		if a == "StrictHostKeyChecking=no" || a == "UserKnownHostsFile=/dev/null" {
			t.Errorf("%s still carries lax option %q", who, a)
		}
	}
}

func TestPinnedHostKeysInEveryBuilder(t *testing.T) {
	cfg := pinnedCfg()
	wantPinned(t, "BaseArgs", BaseArgs(cfg))
	d := &DotfileSyncer{}
	wantPinned(t, "dotfile ssh", d.sshArgs(cfg))
	wantPinned(t, "dotfile scp", d.scpArgs(cfg))
	c := &DefaultClient{}
	wantPinned(t, "exec", c.execArgs(cfg, []string{"id"}, ExecOptions{}))
	wantPinned(t, "connect", c.connectArgs(cfg, ConnectOptions{}))

	r := NewFakeRunner()
	_, _ = (&TmuxManager{Runner: r}).HasSession(context.Background(), cfg, "pod-x")
	wantPinned(t, "tmux", r.Calls[0].Args)
}

func TestPinnedHostKeysInConfigEntry(t *testing.T) {
	e := (&ConfigManager{}).buildEntry("pod-a", pinnedCfg())
	for _, w := range []string{
		"  StrictHostKeyChecking accept-new\n",
		`  UserKnownHostsFile "/s/kh dir/aws-i-1"`,
		"  HostKeyAlias aws-i-1\n",
	} {
		if !strings.Contains(e, w) {
			t.Errorf("entry lacks %q:\n%s", w, e)
		}
	}
	if strings.Contains(e, "/dev/null") {
		t.Errorf("entry has lax known hosts:\n%s", e)
	}
}

// Unpinned configs (own machine, ssh_config alias) leave host-key
// policy to the user's ssh setup in every builder and in the
// generated entry.
func TestUnpinnedConfigAddsNoHostKeyOptions(t *testing.T) {
	cfg := &domain.SSHConfig{Host: "h", User: "u"}
	for _, a := range BaseArgs(cfg) {
		if strings.Contains(a, "HostKeyChecking") || strings.Contains(a, "UserKnownHostsFile") {
			t.Errorf("BaseArgs carries %q: %v", a, BaseArgs(cfg))
		}
	}
	e := (&ConfigManager{}).buildEntry("pod-a", cfg)
	for _, bad := range []string{"StrictHostKeyChecking", "UserKnownHostsFile", "/dev/null"} {
		if strings.Contains(e, bad) {
			t.Errorf("entry carries %q:\n%s", bad, e)
		}
	}
	if !strings.Contains(e, "HostName h") {
		t.Errorf("entry lost its body:\n%s", e)
	}
}
