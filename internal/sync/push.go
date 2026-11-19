package sync

import (
	"context"
	"fmt"
	"strings"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// RsyncService implements Service using rsync over SSH.
type RsyncService struct {
	Runner ssh.Runner
}

// NewRsyncService creates a sync service backed by the
// given command runner.
func NewRsyncService(r ssh.Runner) *RsyncService {
	return &RsyncService{Runner: r}
}

// Push uploads local to remote via rsync.
func (s *RsyncService) Push(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	local, remote string,
	opts Options,
) (Stats, error) {
	// Ensure remote directory exists.
	mkdirArgs := sshArgs(conn, "mkdir", "-p", remote)
	if _, err := s.Runner.Run(
		ctx, "ssh", mkdirArgs...,
	); err != nil {
		return Stats{}, fmt.Errorf(
			"mkdir remote: %w", err,
		)
	}

	args := s.rsyncArgs(conn, opts)
	args = append(args,
		trailingSlash(local),
		conn.Target()+":"+trailingSlash(remote),
	)

	start := time.Now()
	out, err := s.Runner.Run(ctx, "rsync", args...)
	elapsed := time.Since(start)
	if err != nil {
		return Stats{}, fmt.Errorf("rsync push: %w", err)
	}
	return parseStats(out, elapsed), nil
}

// rsyncArgs builds the common rsync flag set.
func (s *RsyncService) rsyncArgs(
	conn *domain.SSHConfig, opts Options,
) []string {
	sshCmd := sshCommand(conn)
	args := []string{
		"-avz", "--stats",
		"-e", sshCmd,
	}

	if opts.DryRun {
		args = append(args, "--dry-run")
	}
	if opts.Delete {
		args = append(args, "--delete")
	}

	excludes := mergeExcludes(opts.Excludes)
	args = append(args, excludeArgs(excludes)...)

	return args
}

// sshCommand builds the -e flag value for rsync.
func sshCommand(conn *domain.SSHConfig) string {
	parts := []string{"ssh"}
	if conn.KeyPath != "" {
		parts = append(parts,
			"-i",
			fmt.Sprintf("'%s'", conn.KeyPath),
		)
	}
	if conn.Port != 0 && conn.Port != 22 {
		parts = append(parts,
			"-p", fmt.Sprintf("%d", conn.Port),
		)
	}
	for _, a := range conn.HostKeyArgs() {
		parts = append(parts, shellQuoteWord(a))
	}
	parts = append(parts, "-o", "LogLevel=ERROR")
	for _, a := range conn.ProxyArgs() {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

// sshArgs builds args for a remote SSH command.
func sshArgs(
	conn *domain.SSHConfig, cmd ...string,
) []string {
	args := make([]string, 0, 8+len(cmd))
	if conn.KeyPath != "" {
		args = append(args, "-i", conn.KeyPath)
	}
	if conn.Port != 0 && conn.Port != 22 {
		args = append(args,
			"-p", fmt.Sprintf("%d", conn.Port),
		)
	}
	args = append(args, conn.HostKeyArgs()...)
	args = append(args, "-o", "LogLevel=ERROR")
	args = append(args, conn.ProxyArgs()...)
	args = append(args, conn.Target())
	args = append(args, cmd...)
	return args
}

// shellQuote single-quotes s for the shell-style word splitting
// rsync applies to its -e value.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shellQuoteWord quotes s only when it holds characters rsync's
// -e word splitting would break.
func shellQuoteWord(s string) string {
	if strings.ContainsAny(s, " \t'\"\\$`") {
		return shellQuote(s)
	}
	return s
}

// trailingSlash ensures the path ends with /.
func trailingSlash(p string) string {
	if strings.HasSuffix(p, "/") {
		return p
	}
	return p + "/"
}
