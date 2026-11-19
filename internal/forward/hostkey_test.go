package forward_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/forward"
	"hop.top/pod/internal/ssh/sshtest"
)

func TestForwardPinnedHostKeys(t *testing.T) {
	r := sshtest.NewFakeRunner()
	cfg := &domain.SSHConfig{Host: "h", User: "u",
		KnownHostsFile: "/s/kh", HostKeyPolicy: "accept-new", HostKeyAlias: "a-1"}
	_ = forward.NewSSHForwarder(r).Forward(context.Background(), testPod(), cfg,
		[]forward.PortMapping{{Local: 1, Remote: 2}})
	_, _ = forward.NewSSHForwarder(r).AutoDetect(context.Background(), testPod(), cfg)
	for _, c := range r.Calls {
		l := c.String()
		for _, w := range []string{"StrictHostKeyChecking=accept-new", "UserKnownHostsFile=/s/kh", "HostKeyAlias=a-1"} {
			if !strings.Contains(l, w) {
				t.Errorf("missing %q: %s", w, l)
			}
		}
		if strings.Contains(l, "/dev/null") || strings.Contains(l, "StrictHostKeyChecking=no") {
			t.Errorf("lax option: %s", l)
		}
	}
}
