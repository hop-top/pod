package model

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hop.top/pod/internal/domain"
)

// Logs returns the output of a model's vLLM process via SSH.
// When follow is true, it tails continuously; otherwise it
// returns the last 100 lines.
func (s *Service) Logs(
	ctx context.Context,
	instanceID string,
	follow bool,
	conn domain.Connector,
) (io.Reader, error) {
	inst, ok := s.instances[instanceID]
	if !ok {
		return nil, ErrInstanceNotFound
	}

	cmd := logsCommand(inst.PID, follow)
	stdout, stderr, err := conn.Exec(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf(
			"logs exec: %w\nstderr: %s", err, stderr,
		)
	}
	return strings.NewReader(stdout), nil
}

// logsCommand builds the shell command to tail vLLM logs.
func logsCommand(pid int, follow bool) string {
	if pid > 0 {
		if follow {
			return fmt.Sprintf(
				"tail -f /proc/%d/fd/1 2>/dev/null", pid,
			)
		}
		return fmt.Sprintf(
			"tail -n 100 /proc/%d/fd/1 2>/dev/null", pid,
		)
	}
	// Fallback: search for vLLM process.
	if follow {
		return "tail -f /tmp/vllm.log 2>/dev/null"
	}
	return "tail -n 100 /tmp/vllm.log 2>/dev/null"
}
