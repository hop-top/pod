package cli

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

func (a *App) newExecCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec <name> -- <command...>",
		Short: "Run a non-interactive command on a pod",
		Long: `Execute a single command on a running pod via its adapter connector.

Stdout and stderr from the remote command are written to stdout and stderr
respectively, and the remote exit code is returned.`,
		Args: cobra.MinimumNArgs(2),
		RunE: a.runExec,
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyNo)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runExec(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	podName := args[0]
	remoteArgs := args[1:]

	r, err := resolveConnector(ctx, a.Comp, podName)
	if err != nil {
		return err
	}
	if r.Pod.Status != domain.StatusRunning {
		return &output.Error{
			Code:         output.CodeConflict,
			Message:      fmt.Sprintf("pod %q is %s (must be running to exec)", r.Pod.Name, r.Pod.Status),
			SuggestedFix: fmt.Sprintf("run `pod start %s` first", r.Pod.Name),
			ExitCode:     4,
		}
	}

	cmdStr := joinRemoteArgs(remoteArgs)
	stdout, stderr, execErr := r.Conn.Exec(ctx, cmdStr)
	if stdout != "" {
		_, _ = io.WriteString(cmd.OutOrStdout(), stdout)
	}
	if stderr != "" {
		_, _ = io.WriteString(cmd.ErrOrStderr(), stderr)
	}
	if execErr != nil {
		var exitErr *exec.ExitError
		if errors.As(execErr, &exitErr) && exitErr.ExitCode() != 0 {
			return &output.Error{
				Code:     output.CodeGeneric,
				Message:  fmt.Sprintf("remote command exited %d on pod %q", exitErr.ExitCode(), r.Pod.Name),
				ExitCode: exitErr.ExitCode(),
			}
		}
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("exec on pod %q: %v", r.Pod.Name, execErr),
			ExitCode: 1,
		}
	}
	return nil
}

// joinRemoteArgs turns an argv slice into a single POSIX shell command line
// for Connector.Exec. Single-element invocations pass through verbatim so
// callers passing a shell snippet work cleanly; multi-element invocations
// single-quote each token.
func joinRemoteArgs(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
