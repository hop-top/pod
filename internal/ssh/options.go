package ssh

// PortMapping maps a local port to a remote port for SSH
// port-forwarding (-L flag).
type PortMapping struct {
	Local  int
	Remote int
}

// ConnectOptions controls behavior of SSHClient.Connect.
type ConnectOptions struct {
	// Port overrides the SSH port (default 22).
	Port int

	// IdentityKey overrides the SSH identity file.
	IdentityKey string

	// ForwardPorts lists ports to forward on connect.
	ForwardPorts []PortMapping

	// SyncDotfiles enables dotfile sync before shell.
	SyncDotfiles bool

	// TmuxPrefix is the prefix prepended to pod name to
	// form the tmux session name. Empty disables tmux.
	TmuxPrefix string
}

// ExecOptions controls behavior of SSHClient.Exec.
type ExecOptions struct {
	// TTY forces pseudo-terminal allocation (-t flag).
	TTY bool

	// Port overrides the SSH port (default 22).
	Port int

	// IdentityKey overrides the SSH identity file.
	IdentityKey string
}

// DefaultConnectOptions returns sensible defaults.
func DefaultConnectOptions() ConnectOptions {
	return ConnectOptions{
		Port:         22,
		SyncDotfiles: true,
		ForwardPorts: DefaultForwardPorts,
		TmuxPrefix:   DefaultTmuxPrefix,
	}
}

// DefaultExecOptions returns sensible defaults.
func DefaultExecOptions() ExecOptions {
	return ExecOptions{
		Port: 22,
	}
}
