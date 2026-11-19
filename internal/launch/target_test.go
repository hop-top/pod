package launch

import (
	"slices"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestSSHArgsAliasAndProxy(t *testing.T) {
	const p = "openssl s_client -quiet -servername %h -connect ssh.example:443"
	cfg := &domain.SSHConfig{Host: "sky-box", ProxyCommand: p}
	args := sshArgs(cfg, "uname")
	if args[len(args)-2] != "sky-box" {
		t.Errorf("destination = %q; want bare alias", args[len(args)-2])
	}
	if !slices.Contains(args, "ProxyCommand="+p) {
		t.Errorf("no ProxyCommand: %v", args)
	}
}
