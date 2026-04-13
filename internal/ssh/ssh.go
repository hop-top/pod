package ssh

import (
	"context"

	"hop.top/pod/internal/domain"
)

// SSHClient provides interactive SSH access and one-off
// command execution against pods.
type SSHClient interface {
	// Connect opens an interactive SSH session to the pod.
	// It orchestrates config upsert, dotfile sync,
	// port-forwarding, and tmux before handing control to
	// the user's terminal.
	Connect(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		opts ConnectOptions,
	) error

	// Exec runs a single command on the pod and returns
	// its combined stdout+stderr output.
	Exec(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		cmd []string,
		opts ExecOptions,
	) ([]byte, error)
}
