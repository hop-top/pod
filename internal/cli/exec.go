package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// execResult is the structured document rendered for `pod exec` under
// --format json or --format yaml.
type execResult struct {
	Pod      string `json:"pod"       yaml:"pod"`
	Command  string `json:"command"   yaml:"command"`
	Stdout   string `json:"stdout"    yaml:"stdout"`
	Stderr   string `json:"stderr"    yaml:"stderr"`
	ExitCode int    `json:"exit_code" yaml:"exit_code"`
}

func (a *App) newExecCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exec [name] -- <command...>",
		Short: "Run a non-interactive command on a pod",
		Long: `Execute a single command on a running pod via its adapter connector.

Without a pod name before '--', targets the active pod (set via 'pod use').
Use --cwd, --env, and --env-file to configure the remote working directory
and environment.

In default text format, stdout and stderr from the remote command are written
directly to stdout and stderr, and the remote exit code is returned. Under
--format json or --format yaml, a structured result document is written to
stdout and a non-zero remote exit code is still propagated.`,
		Args: cobra.ArbitraryArgs,
		RunE: a.runExec,
	}

	cmd.Flags().String("cwd", "", "Working directory on the pod")
	cmd.Flags().StringArray("env", nil, "Environment variable KEY=VALUE (repeatable; overrides --env-file)")
	cmd.Flags().StringSlice("env-file", nil, "Path to a KEY=VALUE env file (repeatable)")

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyNo)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runExec(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")

	podName, remoteArgs, err := parseExecArgs(cmd.ArgsLenAtDash(), args)
	if err != nil {
		return err
	}

	cwd, _ := cmd.Flags().GetString("cwd")
	envFlags, _ := cmd.Flags().GetStringArray("env")
	envFiles, _ := cmd.Flags().GetStringSlice("env-file")

	envMap, err := collectExecEnv(envFiles, envFlags)
	if err != nil {
		return err
	}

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

	cmdStr := buildRemoteCommand(cwd, envMap, remoteArgs)
	stdout, stderr, execErr := r.Conn.Exec(ctx, cmdStr)

	exitCode := 0
	var retErr error
	if execErr != nil {
		var exitErr *exec.ExitError
		if errors.As(execErr, &exitErr) && exitErr.ExitCode() != 0 {
			exitCode = exitErr.ExitCode()
			retErr = &output.Error{
				Code:     output.CodeGeneric,
				Message:  fmt.Sprintf("remote command exited %d on pod %q", exitCode, r.Pod.Name),
				ExitCode: exitCode,
			}
		} else {
			exitCode = 1
			retErr = &output.Error{
				Code:     output.CodeGeneric,
				Message:  fmt.Sprintf("exec on pod %q: %v", r.Pod.Name, execErr),
				ExitCode: 1,
			}
		}
	}

	switch format {
	case output.JSON, output.YAML:
		if err := output.Render(cmd.OutOrStdout(), format, execResult{
			Pod:      r.Pod.Name,
			Command:  cmdStr,
			Stdout:   stdout,
			Stderr:   stderr,
			ExitCode: exitCode,
		}); err != nil {
			return err
		}
	default:
		if stdout != "" {
			_, _ = io.WriteString(cmd.OutOrStdout(), stdout)
		}
		if stderr != "" {
			_, _ = io.WriteString(cmd.ErrOrStderr(), stderr)
		}
	}
	return retErr
}

// parseExecArgs splits positional arguments into an optional pod name and the
// remote argv, using cobra's ArgsLenAtDash position to distinguish active-pod
// fallback (`pod exec -- <cmd...>`) from explicit pod targeting.
func parseExecArgs(dashIdx int, args []string) (podName string, remoteArgs []string, err error) {
	switch {
	case dashIdx == 0:
		podName = ""
		remoteArgs = args
	case dashIdx == 1:
		podName = args[0]
		remoteArgs = args[1:]
	case dashIdx > 1:
		return "", nil, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("expected at most one pod name before '--' (got %d)", dashIdx),
			SuggestedFix: "run `pod exec [name] -- <command...>`",
			ExitCode:     2,
		}
	default: // dashIdx == -1
		if len(args) < 2 {
			return "", nil, &output.Error{
				Code:         output.CodeUsage,
				Message:      "expected <name> <command...> or '-- <command...>' for the active pod",
				SuggestedFix: "run `pod exec <name> -- <command...>` or `pod exec -- <command...>`",
				ExitCode:     2,
			}
		}
		podName = args[0]
		remoteArgs = args[1:]
	}

	if len(remoteArgs) == 0 {
		return "", nil, &output.Error{
			Code:         output.CodeUsage,
			Message:      "missing remote command",
			SuggestedFix: "pass a command to execute, e.g. `pod exec -- ls -la`",
			ExitCode:     2,
		}
	}
	return podName, remoteArgs, nil
}

// collectExecEnv loads env entries from --env-file paths and overlays --env
// flags. --env wins over --env-file on duplicate keys; later entries win over
// earlier ones.
func collectExecEnv(envFiles, envFlags []string) (map[string]string, error) {
	if len(envFiles) == 0 && len(envFlags) == 0 {
		return nil, nil
	}
	env := make(map[string]string)

	for _, path := range envFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, &output.Error{
					Code:     output.CodeNotFound,
					Message:  fmt.Sprintf("env file %q: %v", path, err),
					ExitCode: 3,
				}
			}
			return nil, &output.Error{
				Code:     output.CodeUsage,
				Message:  fmt.Sprintf("read env file %q: %v", path, err),
				ExitCode: 2,
			}
		}
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			raw := strings.TrimRight(line, "\r")
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			entry := strings.TrimLeft(raw, " \t")
			if strings.HasPrefix(entry, "export ") || strings.HasPrefix(entry, "export\t") {
				entry = strings.TrimLeft(entry[len("export"):], " \t")
			}
			k, v, err := parseEnvEntry(entry, fmt.Sprintf("env file %q line %d", path, i+1))
			if err != nil {
				return nil, err
			}
			env[k] = v
		}
	}

	for _, entry := range envFlags {
		k, v, err := parseEnvEntry(entry, "--env")
		if err != nil {
			return nil, err
		}
		env[k] = v
	}

	return env, nil
}

func parseEnvEntry(entry, source string) (string, string, error) {
	key, val, ok := strings.Cut(entry, "=")
	if !ok {
		return "", "", &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("malformed %s entry %q: missing '='", source, entry),
			SuggestedFix: "use KEY=VALUE format",
			ExitCode:     2,
		}
	}
	if !envKeyRe.MatchString(key) {
		return "", "", &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("invalid env key %q in %s", key, source),
			SuggestedFix: "env keys must match ^[A-Za-z_][A-Za-z0-9_]*$",
			ExitCode:     2,
		}
	}
	return key, val, nil
}

// buildRemoteCommand assembles the POSIX shell command sent to Connector.Exec,
// prepending sorted single-quoted exports and an optional cd before the command.
func buildRemoteCommand(cwd string, env map[string]string, remoteArgs []string) string {
	var parts []string
	if len(env) > 0 {
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, "export "+k+"="+shellQuote(env[k]))
		}
	}
	if cwd != "" {
		parts = append(parts, "cd -- "+shellQuote(cwd))
	}
	parts = append(parts, joinRemoteArgs(remoteArgs))
	return strings.Join(parts, " && ")
}

// shellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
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
		quoted[i] = shellQuote(a)
	}
	return strings.Join(quoted, " ")
}
