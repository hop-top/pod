package forward_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/forward"
	"hop.top/pod/internal/ssh/sshtest"
)

const proxy = "openssl s_client -quiet -servername %h -connect ssh.example:443"

func TestForwardAliasAndProxy(t *testing.T) {
	r := sshtest.NewFakeRunner()
	fwd := forward.NewSSHForwarder(r)
	cfg := &domain.SSHConfig{Host: "sky-box", ProxyCommand: proxy}
	err := fwd.Forward(context.Background(), testPod(), cfg,
		[]forward.PortMapping{{Local: 1, Remote: 2}})
	if err != nil {
		t.Fatal(err)
	}
	line := r.Calls[0].String()
	if strings.Contains(line, "@") {
		t.Errorf("alias forward has @: %s", line)
	}
	if !strings.Contains(line, "-o ProxyCommand="+proxy) {
		t.Errorf("forward lacks ProxyCommand: %s", line)
	}
}

func TestAutoDetectAliasAndProxy(t *testing.T) {
	r := sshtest.NewFakeRunner()
	fwd := forward.NewSSHForwarder(r)
	cfg := &domain.SSHConfig{Host: "sky-box", ProxyCommand: proxy}
	_, _ = fwd.AutoDetect(context.Background(), testPod(), cfg)
	line := r.Calls[0].String()
	if strings.Contains(line, "@") || !strings.Contains(line, "ProxyCommand="+proxy) {
		t.Errorf("autodetect line: %s", line)
	}
}
