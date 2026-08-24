package computeruse

import (
	"context"
	"errors"
	"fmt"
	"io"

	"hop.top/pod/internal/domain"
)

// ErrNoTunnel reports that a pod's transport cannot carry a local port
// forward. Not every adapter forwards — the mock adapter's Forward
// hands back a closer over no tunnel and e2b's returns an error — and
// a GUI view is nothing but a tunnel, so it has to fail loudly rather
// than hand back a URL pointing at a port nothing forwards.
var ErrNoTunnel = errors.New(
	"computer-use: pod transport cannot forward ports")

// CanTunnel reports whether a connector can carry a port forward to
// the local machine.
//
// It asks the transport whether it forwards, not whether it speaks
// SSH. The two are not the same question: the docker adapter forwards
// through socat with a nil SSHConfig, and gating on SSH silently
// denied it a display it can serve.
//
// This is the only rule in the package; cli.resolvedConnector.CanTunnel
// delegates here so the two cannot drift.
func CanTunnel(conn domain.Connector) bool {
	return domain.CanForward(conn)
}

// Tunnel is a live local forward onto a pod's noVNC endpoint,
// together with the session recorded for it.
type Tunnel struct {
	// Session is the persisted viewer session. Its ViewURL is the
	// URL to hand the user.
	Session Session
	// Closer stops the forward. Never nil on a successful open.
	Closer io.Closer
}

// OpenTunnel forwards localPort onto the stack's noVNC port and
// returns the resulting session, which the caller persists.
//
// It does not save the session itself: whether a tunnel is worth
// recording is the caller's call, and a store write that failed after
// the forward was already up would leave the two out of step with no
// way to reconcile.
func OpenTunnel(
	ctx context.Context,
	conn domain.Connector,
	podName string,
	localPort int,
	stack Stack,
) (io.Closer, error) {
	if !CanTunnel(conn) {
		return nil, fmt.Errorf(
			"%w: pod %q has no forwarding transport",
			ErrNoTunnel, podName)
	}
	if localPort <= 0 {
		return nil, fmt.Errorf(
			"computer-use: invalid local port %d for pod %q",
			localPort, podName)
	}
	if stack.WebPort <= 0 {
		return nil, fmt.Errorf(
			"computer-use: pod %q has no noVNC port", podName)
	}

	closer, err := conn.Forward(ctx, localPort, stack.WebPort)
	if err != nil {
		return nil, fmt.Errorf(
			"computer-use: forward %d->%d for pod %q: %w",
			localPort, stack.WebPort, podName, err)
	}
	if closer == nil {
		return nil, fmt.Errorf(
			"%w: pod %q returned no forward", ErrNoTunnel, podName)
	}
	return closer, nil
}
