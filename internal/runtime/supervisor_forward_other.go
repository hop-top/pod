//go:build !unix

package runtime

import (
	"context"
	"errors"

	"hop.top/pod/internal/domain"
)

// SSHForwarder is unavailable off unix: the forward is a detached ssh
// process with a unix socket.
type SSHForwarder struct{}

func (SSHForwarder) Start(context.Context, *domain.SSHConfig, string, string) (int, error) {
	return 0, errors.New("supervisor forwarding needs a unix host")
}

func (SSHForwarder) Stop(int, string) error { return nil }
