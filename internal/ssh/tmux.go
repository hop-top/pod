package ssh

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// validSessionName matches safe tmux session names.
var validSessionName = regexp.MustCompile(
	`^[A-Za-z0-9_-]+$`,
)

// DefaultTmuxPrefix is the default prefix for pod tmux
// session names.
const DefaultTmuxPrefix = "pod-"

// TmuxManager manages remote tmux sessions on pods.
type TmuxManager struct {
	Runner Runner
	Prefix string
}

// NewTmuxManager returns a manager with the default prefix.
func NewTmuxManager(runner Runner) *TmuxManager {
	return &TmuxManager{
		Runner: runner,
		Prefix: DefaultTmuxPrefix,
	}
}

// SessionName returns the tmux session name for a pod.
func (m *TmuxManager) SessionName(pod *domain.Pod) string {
	return m.Prefix + pod.Name
}

// HasSession checks whether a tmux session exists on the
// remote pod.
func (m *TmuxManager) HasSession(
	ctx context.Context,
	cfg *domain.SSHConfig,
	session string,
) (bool, error) {
	if !validSessionName.MatchString(session) {
		return false, fmt.Errorf(
			"invalid tmux session name: %q", session,
		)
	}

	args := sshBaseArgs(cfg)
	args = append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
		fmt.Sprintf(
			"tmux has-session -t %s", session,
		),
	)

	_, err := m.Runner.Run(ctx, "ssh", args...)
	if err != nil {
		// exit code 1 = session not found
		if isExitCode(err, 1) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// AttachOrCreate returns SSH args that will attach to an
// existing tmux session or create a new one. The caller
// passes these args to the interactive SSH command.
func (m *TmuxManager) AttachOrCreate(
	ctx context.Context,
	cfg *domain.SSHConfig,
	session string,
) ([]string, error) {
	if !validSessionName.MatchString(session) {
		return nil, fmt.Errorf(
			"invalid tmux session name: %q", session,
		)
	}

	exists, err := m.HasSession(ctx, cfg, session)
	if err != nil {
		return nil, fmt.Errorf("tmux check: %w", err)
	}

	var tmuxCmd string
	if exists {
		tmuxCmd = fmt.Sprintf(
			"tmux attach-session -t %s", session,
		)
	} else {
		tmuxCmd = fmt.Sprintf(
			"tmux new-session -s %s", session,
		)
	}

	return []string{"-t", tmuxCmd}, nil
}

// AttachReadOnly returns SSH args that attach a read-only
// client to an existing tmux session. Unlike AttachOrCreate it
// never creates one: watching presumes a session already runs,
// so a missing session is a NOT_FOUND envelope, not a new shell.
//
// tmux `-r` is an alias for `-f read-only,ignore-size`: only
// keys bound to detach-client or switch-client reach the
// server, and the viewer's window never constrains the driver's
// session size.
//
// Read-only clients cannot enter copy-mode (tmux #3488), so the
// viewer sees the live tail with no scrollback.
func (m *TmuxManager) AttachReadOnly(
	ctx context.Context,
	cfg *domain.SSHConfig,
	session string,
) ([]string, error) {
	if !validSessionName.MatchString(session) {
		return nil, fmt.Errorf(
			"invalid tmux session name: %q", session,
		)
	}

	exists, err := m.HasSession(ctx, cfg, session)
	if err != nil {
		return nil, fmt.Errorf("tmux check: %w", err)
	}
	if !exists {
		return nil, &output.Error{
			Code: output.CodeNotFound,
			Message: fmt.Sprintf(
				"no tmux session %q to view on %s",
				session, cfg.Host,
			),
			SuggestedFix: "run `pod ssh` to start a session, then retry",
			ExitCode:     3,
		}
	}

	return []string{"-t", fmt.Sprintf(
		"tmux attach-session -r -t %s", session,
	)}, nil
}

// Kill destroys a remote tmux session. No-op if absent.
func (m *TmuxManager) Kill(
	ctx context.Context,
	cfg *domain.SSHConfig,
	session string,
) error {
	exists, err := m.HasSession(ctx, cfg, session)
	if err != nil {
		return fmt.Errorf("tmux check: %w", err)
	}
	if !exists {
		return nil
	}

	args := sshBaseArgs(cfg)
	args = append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
		fmt.Sprintf("tmux kill-session -t %s", session),
	)

	_, err = m.Runner.Run(ctx, "ssh", args...)
	return err
}

// BaseArgs returns the common SSH flags for cfg, for callers
// outside this package that build their own ssh invocations.
func BaseArgs(cfg *domain.SSHConfig) []string { return sshBaseArgs(cfg) }

// sshBaseArgs builds common SSH flags for non-interactive
// commands.
func sshBaseArgs(cfg *domain.SSHConfig) []string {
	args := []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
	}
	if cfg.Port != 0 && cfg.Port != 22 {
		args = append(
			args, "-p", fmt.Sprintf("%d", cfg.Port),
		)
	}
	if cfg.KeyPath != "" {
		args = append(args, "-i", cfg.KeyPath)
	}
	return args
}

// exitCoder is implemented by errors that carry a process
// exit code (exec.ExitError and test fakes).
type exitCoder interface {
	ExitCode() int
}

// isExitCode checks whether err carries the given exit
// code via the exitCoder interface.
func isExitCode(err error, code int) bool {
	if ec, ok := err.(exitCoder); ok {
		return ec.ExitCode() == code
	}
	return false
}

// sshBaseArgsStr is a helper used in tests to validate
// base args are included.
func containsSSHBaseArgs(args []string) bool {
	joined := strings.Join(args, " ")
	return strings.Contains(
		joined, "StrictHostKeyChecking=no",
	)
}
