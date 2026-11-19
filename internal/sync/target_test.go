package sync_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh/sshtest"
	psync "hop.top/pod/internal/sync"
)

const proxy = "openssl s_client -quiet -servername %h -connect ssh.example:443"

func TestPushPullAliasAndProxy(t *testing.T) {
	cfg := &domain.SSHConfig{Host: "sky-box", ProxyCommand: proxy}
	r := sshtest.NewFakeRunner()
	svc := psync.NewRsyncService(r)
	if _, err := svc.Push(context.Background(), testPod(), cfg, "/l", "/r", psync.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Pull(context.Background(), testPod(), cfg, "/r", "/l", psync.Options{}); err != nil {
		t.Fatal(err)
	}
	if len(r.Calls) != 3 {
		t.Fatalf("calls = %d", len(r.Calls))
	}
	for _, c := range r.Calls {
		line := c.String()
		if strings.Contains(line, "@") {
			t.Errorf("alias call has @: %s", line)
		}
		if !strings.Contains(line, "ProxyCommand="+proxy) {
			t.Errorf("call lacks ProxyCommand: %s", line)
		}
	}
	// rsync -e value is word-split by rsync: proxy must stay one word.
	e := r.Calls[1].Args[indexOf(r.Calls[1].Args, "-e")+1]
	if !strings.Contains(e, "'ProxyCommand="+proxy+"'") {
		t.Errorf("rsync -e does not quote ProxyCommand: %s", e)
	}
	if got := r.Calls[1].Args[len(r.Calls[1].Args)-1]; got != "sky-box:/r/" {
		t.Errorf("rsync target = %q", got)
	}
}

func indexOf(a []string, s string) int {
	for i, v := range a {
		if v == s {
			return i
		}
	}
	return -1
}
