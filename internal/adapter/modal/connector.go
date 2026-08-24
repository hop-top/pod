package modal

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks.
var (
	_ poddomain.Connector     = (*modalConnector)(nil)
	_ poddomain.PortForwarder = (*modalConnector)(nil)
)

// modalConnector implements Connector via the Modal SDK. It is
// NOT SSH-capable; SSHConfig returns nil.
type modalConnector struct {
	sandboxID string
	client    ModalClient
}

func (c *modalConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	res, err := c.client.Exec(ctx, c.sandboxID, cmd)
	if err != nil {
		return "", res.Stderr, fmt.Errorf(
			"modal exec: %w", err,
		)
	}
	if res.ExitCode != 0 {
		return res.Stdout, res.Stderr, fmt.Errorf(
			"modal exec: exit status %d", res.ExitCode,
		)
	}
	return res.Stdout, res.Stderr, nil
}

func (c *modalConnector) Upload(
	ctx context.Context,
	local, remote string,
) error {
	if err := c.client.Upload(
		ctx, c.sandboxID, local, remote,
	); err != nil {
		return fmt.Errorf("modal upload: %w", err)
	}
	return nil
}

func (c *modalConnector) Download(
	ctx context.Context,
	remote, local string,
) error {
	if err := c.client.Download(
		ctx, c.sandboxID, remote, local,
	); err != nil {
		return fmt.Errorf("modal download: %w", err)
	}
	return nil
}

// listenAddr builds the local end of a forward.
//
// 127.0.0.1 is load-bearing, same as the docker adapter's
// socat bind: a bare ":port" listens on every interface and
// would hand the forward to the LAN. The docker adapter shipped
// that hole once; binding loopback here is what keeps this
// relay reachable only by the machine's own user.
func listenAddr(localPort int) string {
	return net.JoinHostPort(
		"127.0.0.1", strconv.Itoa(localPort),
	)
}

// Forward opens 127.0.0.1:localPort and relays each accepted
// connection to the Modal tunnel for remotePort.
//
// SECURITY — read before relying on this for anything private:
// the far end of the relay is a PUBLIC, UNAUTHENTICATED
// endpoint. Modal tunnels terminate on *.modal.host, not on a
// private link; the socket this relay dials is reachable by
// anyone on the internet who learns its host:port, with no
// authentication in front of it, for as long as the sandbox
// lives. The local loopback bind protects the LOCAL end only —
// it does not, and cannot, retract the remote exposure that
// declaring the port created. Whatever listens on remotePort
// inside the sandbox must carry its own authentication, or be
// something the user accepts exposing.
//
// The tunnel only exists for ports declared in
// modal.unencrypted_ports at create time; forwarding to an
// undeclared port fails here with that remedy, before any local
// port is opened, so a refused forward never leaves a listener
// behind.
func (c *modalConnector) Forward(
	ctx context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	host, port, err := c.client.TunnelAddr(
		ctx, c.sandboxID, remotePort,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"modal forward: no tunnel for container "+
				"port %d (tunnels exist only for ports "+
				"declared in modal.unencrypted_ports at "+
				"create time): %w", remotePort, err,
		)
	}

	ln, err := net.Listen("tcp", listenAddr(localPort))
	if err != nil {
		return nil, fmt.Errorf(
			"modal forward: listen %s: %w",
			listenAddr(localPort), err,
		)
	}

	relay := &tunnelRelay{
		listener: ln,
		target: net.JoinHostPort(
			host, strconv.Itoa(port),
		),
	}
	go relay.serve()
	return relay, nil
}

// CanForward reports true: Forward binds a real loopback port
// that carries traffic onto the sandbox — for pods that
// declared the port at create time. Undeclared ports refuse in
// Forward itself, before a URL can be minted over them, which
// is the failure shape PortForwarder asks for.
func (c *modalConnector) CanForward() bool { return true }

// SSHConfig returns nil; Modal is not SSH-capable.
func (c *modalConnector) SSHConfig() *poddomain.SSHConfig {
	return nil
}

// tunnelRelay accepts loopback connections and pipes each to
// the tunnel's public socket. Close stops the listener and
// severs every live connection, mirroring how the docker
// adapter's killed socat drops its conns.
type tunnelRelay struct {
	listener net.Listener
	target   string

	mu     sync.Mutex
	conns  []net.Conn
	closed bool
}

func (r *tunnelRelay) serve() {
	for {
		local, err := r.listener.Accept()
		if err != nil {
			// Listener closed (or fatally broken):
			// stop accepting. Live relays keep
			// draining until Close severs them.
			return
		}
		remote, err := net.Dial("tcp", r.target)
		if err != nil {
			_ = local.Close()
			continue
		}
		if !r.track(local, remote) {
			// Closed while dialing; don't leak.
			_ = local.Close()
			_ = remote.Close()
			return
		}
		go pipe(local, remote)
		go pipe(remote, local)
	}
}

// track registers a conn pair, refusing after Close.
func (r *tunnelRelay) track(pair ...net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.conns = append(r.conns, pair...)
	return true
}

func pipe(dst io.WriteCloser, src io.Reader) {
	_, _ = io.Copy(dst, src)
	_ = dst.Close()
}

func (r *tunnelRelay) Close() error {
	r.mu.Lock()
	r.closed = true
	conns := r.conns
	r.conns = nil
	r.mu.Unlock()

	err := r.listener.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	return err
}
