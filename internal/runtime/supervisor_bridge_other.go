//go:build !unix

package runtime

import (
	"context"
	"errors"
	"time"

	"hop.top/pod/internal/domain"
)

// SSHBridge is unavailable off unix: the bridge is a detached helper
// process with a unix socket.
type SSHBridge struct {
	Exe, SSHBin string
	Wait        time.Duration
}

func (SSHBridge) Start(context.Context, *domain.SSHConfig, string, string) (int, error) {
	return 0, errors.New("the supervisor bridge needs a unix host")
}

func (SSHBridge) Stop(int, string) error { return nil }

// BridgeMain is unavailable off unix.
func BridgeMain([]string) error {
	return errors.New("the supervisor bridge needs a unix host")
}
