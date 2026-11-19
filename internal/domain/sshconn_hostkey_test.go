package domain

import (
	"reflect"
	"testing"
)

// An unpinned config (the user's own machine, an ssh_config alias)
// adds no host-key options: ssh applies the user's known_hosts and
// StrictHostKeyChecking policy. The old "no" + /dev/null pair is
// gone for good; the former assertion pinned that defect.
func TestHostKeyArgsUnpinnedLeavesSSHDefaults(t *testing.T) {
	for _, c := range []*SSHConfig{
		{},
		{HostKeyPolicy: "accept-new", HostKeyAlias: "x-1"}, // no file: nothing to pin to
	} {
		if got := c.HostKeyArgs(); len(got) != 0 {
			t.Errorf("%+v: got %v; want none", c, got)
		}
	}
}

func TestHostKeyArgsPinned(t *testing.T) {
	c := &SSHConfig{KnownHostsFile: "/s/kh", HostKeyPolicy: "accept-new", HostKeyAlias: "aws-i-1"}
	got := c.HostKeyArgs()
	want := []string{
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=/s/kh",
		"-o", "HostKeyAlias=aws-i-1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v; want %v", got, want)
	}
	// pinned file without explicit policy is strict, never lax
	c = &SSHConfig{KnownHostsFile: "/s/kh"}
	if g := c.HostKeyArgs(); g[1] != "StrictHostKeyChecking=yes" {
		t.Errorf("default pinned policy = %v", g)
	}
}
