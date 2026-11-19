package domain

import (
	"reflect"
	"testing"
)

func TestHostKeyArgsLegacyDefault(t *testing.T) {
	got := (&SSHConfig{}).HostKeyArgs()
	want := []string{"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v; want %v", got, want)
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
