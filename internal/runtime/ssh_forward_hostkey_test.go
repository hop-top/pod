//go:build unix

package runtime

import (
	"slices"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestSSHForwardArgsPinnedHostKeys(t *testing.T) {
	cfg := &domain.SSHConfig{Host: "h", User: "u",
		KnownHostsFile: "/s/kh", HostKeyPolicy: "accept-new", HostKeyAlias: "a-1"}
	args := SSHForwardArgs(cfg, "/l", "/r")
	for _, w := range []string{"StrictHostKeyChecking=accept-new", "UserKnownHostsFile=/s/kh", "HostKeyAlias=a-1"} {
		if !slices.Contains(args, w) {
			t.Errorf("missing %q: %v", w, args)
		}
	}
	for _, bad := range []string{"StrictHostKeyChecking=no", "UserKnownHostsFile=/dev/null"} {
		if slices.Contains(args, bad) {
			t.Errorf("lax option %q: %v", bad, args)
		}
	}
}
