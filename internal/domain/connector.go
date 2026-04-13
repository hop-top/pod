package domain

import (
	"context"
	"io"
)

// SSHConfig holds SSH connection details for SSH-capable adapters.
type SSHConfig struct {
	Host    string
	Port    int
	User    string
	KeyPath string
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
