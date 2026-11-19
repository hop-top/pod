package domain

import (
	"reflect"
	"testing"
)

func TestSSHConfigTarget(t *testing.T) {
	if got := (&SSHConfig{Host: "h", User: "u"}).Target(); got != "u@h" {
		t.Errorf("with user = %q", got)
	}
	if got := (&SSHConfig{Host: "alias"}).Target(); got != "alias" {
		t.Errorf("alias-only = %q; want bare host", got)
	}
}

func TestSSHConfigProxyArgs(t *testing.T) {
	if got := (&SSHConfig{}).ProxyArgs(); got != nil {
		t.Errorf("direct = %v; want nil", got)
	}
	got := (&SSHConfig{ProxyCommand: "nc %h 443"}).ProxyArgs()
	want := []string{"-o", "ProxyCommand=nc %h 443"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v; want %v", got, want)
	}
}
