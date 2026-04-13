package model

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Logs returns the output of a model's vLLM process.
// When follow is true, it tails continuously; otherwise it
// returns the last 100 lines.
func (s *Service) Logs(
	ctx context.Context,
	instanceID string,
	follow bool,
) (io.Reader, error) {
	inst, ok := s.instances[instanceID]
	if !ok {
		return nil, ErrInstanceNotFound
	}

	cmd := logsCommand(inst.PID, inst.ID, follow)
	stdout, stderr, err := s.conn.Exec(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf(
			"logs exec: %w\nstderr: %s", err, stderr,
		)
	}
	return strings.NewReader(stdout), nil
}

// logsCommand builds the shell command to tail vLLM logs.
func logsCommand(
	pid int, instanceID string, follow bool,
) string {
	if pid > 0 {
		if follow {
			return fmt.Sprintf(
				"tail -f /proc/%d/fd/1 2>/dev/null",
				pid,
			)
		}
		return fmt.Sprintf(
			"tail -n 100 /proc/%d/fd/1 2>/dev/null",
			pid,
		)
	}
	logFile := fmt.Sprintf(
		"/tmp/vllm-%s.log", instanceID,
	)
	if follow {
		return fmt.Sprintf(
			"tail -f %s 2>/dev/null", logFile,
		)
	}
	return fmt.Sprintf(
		"tail -n 100 %s 2>/dev/null", logFile,
	)
}
