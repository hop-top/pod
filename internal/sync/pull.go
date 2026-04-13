package sync

import (
	"context"
	"fmt"
	"time"

	"hop.top/pod/internal/domain"
)

// Pull downloads remote files to local via rsync.
func (s *RsyncService) Pull(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	remote, local string,
	opts Options,
) (Stats, error) {
	args := s.rsyncArgs(conn, opts)
	args = append(args,
		fmt.Sprintf(
			"%s@%s:%s",
			conn.User, conn.Host,
			trailingSlash(remote),
		),
		trailingSlash(local),
	)

	start := time.Now()
	out, err := s.Runner.Run(ctx, "rsync", args...)
	elapsed := time.Since(start)
	if err != nil {
		return Stats{}, fmt.Errorf("rsync pull: %w", err)
	}
	return parseStats(out, elapsed), nil
}
