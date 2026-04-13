package sync

import (
	"context"
	"time"

	"hop.top/pod/internal/domain"
)

// Stats reports transfer metrics.
type Stats struct {
	Files   int
	Bytes   int64
	Elapsed time.Duration
}

// Service provides file synchronisation between the local
// machine and a remote pod via rsync over SSH.
type Service interface {
	// Push uploads local files to the remote pod.
	Push(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		local, remote string,
		opts Options,
	) (Stats, error)

	// Pull downloads remote files to the local machine.
	Pull(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		remote, local string,
		opts Options,
	) (Stats, error)

	// Watch monitors local for changes and incrementally
	// pushes to remote. Blocks until ctx is cancelled.
	Watch(
		ctx context.Context,
		pod *domain.Pod,
		conn *domain.SSHConfig,
		local, remote string,
		opts WatchOptions,
	) error
}
