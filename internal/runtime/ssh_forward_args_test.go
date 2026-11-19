//go:build unix

package runtime

import (
	"slices"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestSSHForwardArgsAliasOnly(t *testing.T) {
	args := SSHForwardArgs(&domain.SSHConfig{Host: "sky-box"}, "/l.sock", "/r.sock")
	if got := args[len(args)-1]; got != "sky-box" {
		t.Errorf("destination = %q; want bare alias", got)
	}
}

func TestSSHForwardArgsProxy(t *testing.T) {
	const p = "openssl s_client -quiet -servername %h -connect ssh.example:443"
	args := SSHForwardArgs(&domain.SSHConfig{Host: "h", User: "u", ProxyCommand: p}, "/l", "/r")
	if !slices.Contains(args, "ProxyCommand="+p) {
		t.Errorf("no ProxyCommand: %s", strings.Join(args, " "))
	}
	if args[len(args)-1] != "u@h" {
		t.Errorf("destination = %q", args[len(args)-1])
	}
}
