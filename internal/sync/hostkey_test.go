package sync_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh/sshtest"
	psync "hop.top/pod/internal/sync"
)

func TestSyncPinnedHostKeys(t *testing.T) {
	cfg := &domain.SSHConfig{Host: "h", User: "u",
		KnownHostsFile: "/s/kh dir/a-1", HostKeyPolicy: "accept-new", HostKeyAlias: "a-1"}
	r := sshtest.NewFakeRunner()
	svc := psync.NewRsyncService(r)
	if _, err := svc.Push(context.Background(), testPod(), cfg, "/l", "/r", psync.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Calls {
		l := c.String()
		if strings.Contains(l, "/dev/null") || strings.Contains(l, "StrictHostKeyChecking=no") {
			t.Errorf("lax option: %s", l)
		}
		for _, w := range []string{"StrictHostKeyChecking=accept-new", "HostKeyAlias=a-1"} {
			if !strings.Contains(l, w) {
				t.Errorf("missing %q: %s", w, l)
			}
		}
	}
	// rsync -e is word-split: a path with a space must stay one word
	e := r.Calls[1].Args[indexOf(r.Calls[1].Args, "-e")+1]
	if !strings.Contains(e, "'UserKnownHostsFile=/s/kh dir/a-1'") {
		t.Errorf("known_hosts path not quoted in -e: %s", e)
	}
}
