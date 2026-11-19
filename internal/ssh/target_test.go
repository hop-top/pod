package ssh

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

const testProxy = "openssl s_client -quiet -servername %h -connect ssh.example:443"

func aliasCfg() *domain.SSHConfig { return &domain.SSHConfig{Host: "sky-box"} }

func proxyCfg() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host: "dbx.ssh.example", User: "user", ProxyCommand: testProxy,
	}
}

func hasPair(args []string, a, b string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == a && args[i+1] == b {
			return true
		}
	}
	return false
}

func TestBaseArgsCarryProxyCommand(t *testing.T) {
	if !hasPair(BaseArgs(proxyCfg()), "-o", "ProxyCommand="+testProxy) {
		t.Errorf("BaseArgs lacks ProxyCommand: %v", BaseArgs(proxyCfg()))
	}
	for _, a := range BaseArgs(aliasCfg()) {
		if strings.HasPrefix(a, "ProxyCommand") {
			t.Errorf("direct config got ProxyCommand: %v", a)
		}
	}
}

func TestExecArgsAliasHasNoAt(t *testing.T) {
	c := &DefaultClient{}
	args := c.execArgs(aliasCfg(), []string{"id"}, ExecOptions{})
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "@") {
		t.Errorf("alias exec args contain @: %s", joined)
	}
	if args[len(args)-2] != "sky-box" {
		t.Errorf("destination = %v", args)
	}
}

func TestExecArgsProxy(t *testing.T) {
	c := &DefaultClient{}
	args := c.execArgs(proxyCfg(), []string{"id"}, ExecOptions{})
	if !hasPair(args, "-o", "ProxyCommand="+testProxy) {
		t.Errorf("exec args lack ProxyCommand: %v", args)
	}
}

func TestTmuxHasSessionAliasAndProxy(t *testing.T) {
	r := NewFakeRunner()
	m := &TmuxManager{Runner: r}
	if _, err := m.HasSession(context.Background(), aliasCfg(), "pod-x"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Calls[0].String(), "@") {
		t.Errorf("alias tmux call has @: %s", r.Calls[0])
	}
	r2 := NewFakeRunner()
	m2 := &TmuxManager{Runner: r2}
	_, _ = m2.HasSession(context.Background(), proxyCfg(), "pod-x")
	if !hasPair(r2.Calls[0].Args, "-o", "ProxyCommand="+testProxy) {
		t.Errorf("tmux call lacks ProxyCommand: %s", r2.Calls[0])
	}
}

func TestDotfileArgs(t *testing.T) {
	d := &DotfileSyncer{}
	for name, args := range map[string][]string{
		"ssh": d.sshArgs(proxyCfg()), "scp": d.scpArgs(proxyCfg()),
	} {
		if !hasPair(args, "-o", "ProxyCommand="+testProxy) {
			t.Errorf("%s args lack ProxyCommand: %v", name, args)
		}
	}
}

func TestDotfileUploadAliasNoAt(t *testing.T) {
	r := NewFakeRunner()
	d := &DotfileSyncer{Runner: r}
	if err := d.upload(context.Background(), aliasCfg(), "/tmp/f", ".f"); err != nil {
		t.Fatal(err)
	}
	if got := r.Calls[0].Args[len(r.Calls[0].Args)-1]; got != "sky-box:~/.f" {
		t.Errorf("scp target = %q", got)
	}
}

func TestBuildEntryAliasAndProxy(t *testing.T) {
	m := &ConfigManager{}
	e := m.buildEntry("pod-a", aliasCfg())
	if strings.Contains(e, "\n  User ") {
		t.Errorf("alias entry has User line:\n%s", e)
	}
	e = m.buildEntry("pod-a", proxyCfg())
	if !strings.Contains(e, "  ProxyCommand "+testProxy+"\n") {
		t.Errorf("entry lacks ProxyCommand:\n%s", e)
	}
	if !strings.Contains(e, "  User user\n") {
		t.Errorf("entry lacks User:\n%s", e)
	}
}
