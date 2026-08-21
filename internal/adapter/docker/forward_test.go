package docker

import (
	"strings"
	"testing"
)

// TestListenAddressBindsLoopbackOnly pins where the local end of a
// forward listens.
//
// socat's TCP-LISTEN binds every interface unless bind= says
// otherwise, so the address built here was reachable from the LAN:
// verified on a real host as "TCP *:<port> (LISTEN)" accepting a
// connection to the machine's LAN address. ADR-014's no-public-ports
// rule held on the pod side the whole time — the gap was the owner's
// own machine, where the noVNC endpoint was exposed behind nothing
// but the display's 8-character password.
//
// SSH-backed adapters never had this: `ssh -L` binds loopback unless
// asked otherwise.
func TestListenAddressBindsLoopbackOnly(t *testing.T) {
	got := listenAddress(62088)

	if !strings.Contains(got, "bind=127.0.0.1") {
		t.Errorf("listen address %q does not bind loopback; the "+
			"forward would accept connections from the network",
			got)
	}
	if !strings.HasPrefix(got, "TCP-LISTEN:62088,") {
		t.Errorf("listen address %q lost the port", got)
	}
	// fork lets one listener serve more than a single connection;
	// dropping it would break reconnecting to the viewer.
	if !strings.Contains(got, "fork") {
		t.Errorf("listen address %q dropped fork", got)
	}
}

// TestForwardTargetsTheContainerLoopback keeps the far end honest:
// the pod-side socat must reach the container's own loopback, which
// is where Xvnc and noVNC bind.
func TestForwardTargetsTheContainerLoopback(t *testing.T) {
	got := forwardTarget("abc123", 6080)

	if !strings.Contains(got, "abc123") {
		t.Errorf("target %q does not name the container", got)
	}
	if !strings.Contains(got, `TCP:localhost\:6080`) {
		t.Errorf("target %q does not reach the container's "+
			"loopback port", got)
	}
}
