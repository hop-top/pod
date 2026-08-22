package sshonly

import (
	"context"
	"fmt"
	"net"
	"time"
)

// dialTimeout bounds the reachability probe. A BYO box is either
// listening or it is not; waiting longer only delays the error.
const dialTimeout = 2 * time.Second

// TCPPinger reports SSH reachability by opening a TCP connection to
// the host's SSH port. It deliberately performs no SSH handshake:
// the adapter only needs to know the box is up and accepting, and a
// handshake would require credentials the probe does not have.
//
// This is the production Pinger. Until it existed, the only
// implementations lived in test files, so cmd/pod had nothing to pass
// to New and the SSH-only adapter never registered at all — `pod
// create --provider ssh` reported "no adapter for provider" while
// `pod adapter list` advertised ssh as built-in.
type TCPPinger struct{}

// Compile-time check.
var _ Pinger = (*TCPPinger)(nil)

func (p *TCPPinger) Ping(ctx context.Context, host string, port int) error {
	addr := fmt.Sprintf("%s:%d", host, port)
	var d net.Dialer
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("ssh unreachable at %s: %w", addr, err)
	}
	return conn.Close()
}
