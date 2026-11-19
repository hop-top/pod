package domain

import (
	"context"
	"io"
)

// SSHConfig holds SSH connection details for SSH-capable adapters.
type SSHConfig struct {
	Host string
	Port int
	// User is the login name. Empty means Host is an ssh_config
	// alias (or the ssh default user applies): destinations are
	// then rendered without a "user@" prefix.
	User    string
	KeyPath string
	// ProxyCommand is passed to ssh as -o ProxyCommand=... for
	// transports that cannot be reached with a plain TCP dial
	// (for example a TLS gateway). Empty means direct.
	ProxyCommand string

	// KnownHostsFile pins host keys for this endpoint. Empty keeps
	// the legacy behavior (no verification, /dev/null) used by
	// connectors that predate pinning.
	KnownHostsFile string
	// HostKeyPolicy is the StrictHostKeyChecking value used with
	// KnownHostsFile: "accept-new" pins on first contact and
	// refuses a changed key; "yes" refuses unknown keys. Empty
	// means "yes".
	HostKeyPolicy string
	// HostKeyAlias keys the known_hosts entry by a stable name
	// (provider + instance id) instead of the address, so a
	// recycled or changed IP cannot inherit or evade a pin.
	HostKeyAlias string
}

// HostKeyArgs returns the ssh/scp options that verify the host
// key: the pinned known_hosts file when set, otherwise the legacy
// unverified pair.
func (c *SSHConfig) HostKeyArgs() []string {
	if c.KnownHostsFile == "" {
		return []string{
			"-o", "StrictHostKeyChecking=no",
			"-o", "UserKnownHostsFile=/dev/null",
		}
	}
	policy := c.HostKeyPolicy
	if policy == "" {
		policy = "yes"
	}
	args := []string{
		"-o", "StrictHostKeyChecking=" + policy,
		"-o", "UserKnownHostsFile=" + c.KnownHostsFile,
	}
	if c.HostKeyAlias != "" {
		args = append(args, "-o", "HostKeyAlias="+c.HostKeyAlias)
	}
	return args
}

// Target returns the ssh destination: user@host, or just host
// when User is empty (alias-only config).
func (c *SSHConfig) Target() string {
	if c.User == "" {
		return c.Host
	}
	return c.User + "@" + c.Host
}

// ProxyArgs returns the ssh option pair carrying ProxyCommand,
// or nil when the config is direct.
func (c *SSHConfig) ProxyArgs() []string {
	if c.ProxyCommand == "" {
		return nil
	}
	return []string{"-o", "ProxyCommand=" + c.ProxyCommand}
}

// Connector abstracts the transport layer between the local
// CLI and a remote pod. SSH is one implementation; SDK-based
// transports (e.g., E2B) are another.
type Connector interface {
	// Exec runs a command on the remote pod.
	Exec(ctx context.Context, cmd string) (stdout, stderr string, err error)

	// Upload transfers a local file to the remote pod.
	Upload(ctx context.Context, local, remote string) error

	// Download transfers a remote file to the local machine.
	Download(ctx context.Context, remote, local string) error

	// Forward opens a port tunnel. Close the returned Closer
	// to stop forwarding.
	Forward(ctx context.Context, localPort, remotePort int) (io.Closer, error)

	// SSHConfig returns SSH connection details, or nil if the
	// adapter is not SSH-capable. Commands like `pod ssh`
	// require a non-nil SSHConfig.
	SSHConfig() *SSHConfig
}

// PortForwarder is the optional half of Connector that declares
// whether Forward actually carries traffic.
//
// Every Connector has a Forward method because the interface
// demands one, but having the method proves nothing: the mock
// adapter returns a closer over no tunnel and e2b returns an
// error. Neither can be distinguished from a working transport by
// signature alone, and SSH is the wrong proxy for the answer —
// the docker adapter forwards through socat with no SSH at all.
//
// A connector that can hand a local port to the user implements
// this and returns true. Everything else stays silent and is
// treated as incapable, so a new adapter is honest by default:
// the failure mode of forgetting to opt in is a refused view,
// never a URL pointing at a port nothing serves.
type PortForwarder interface {
	// CanForward reports whether Forward opens a real local
	// port onto the pod.
	//
	// Implementations MUST tolerate a nil receiver: a typed nil
	// satisfies this interface and reaches the method. Answering
	// from a constant is the way to do that, and is what every
	// adapter here does.
	CanForward() bool
}

// CanForward reports whether conn can carry a port forward to the
// local machine. It is the single rule every tunnelling caller
// gates on.
//
// Nil connectors, and connectors that do not implement
// PortForwarder, are incapable.
//
// The nil check is redundant with the type assertion below — a nil
// interface satisfies nothing — and stays because it names the
// condition where it is true. A typed nil does reach CanForward,
// which is why every implementation answers from a constant rather
// than from receiver state.
func CanForward(conn Connector) bool {
	if conn == nil {
		return false
	}
	fwd, ok := conn.(PortForwarder)
	return ok && fwd.CanForward()
}
