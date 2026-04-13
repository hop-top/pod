package launch

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// RemoteIDELauncher handles remote IDE tool launches:
// SSH config upsert, remote server install, then open.
type RemoteIDELauncher struct {
	Runner    Runner
	SSHConfig *ssh.ConfigManager
}

// Launch opens a remote IDE on the target pod.
func (l *RemoteIDELauncher) Launch(
	ctx context.Context,
	pod *domain.Pod,
	tool ToolConfig,
	opts LaunchOptions,
) error {
	conn := pod.Metadata["ssh_host"]
	if conn == "" {
		return fmt.Errorf(
			"pod %q has no SSH host in metadata",
			pod.Name,
		)
	}

	sshCfg := &domain.SSHConfig{
		Host:    pod.Metadata["ssh_host"],
		Port:    22,
		User:    pod.Metadata["ssh_user"],
		KeyPath: pod.Metadata["ssh_key"],
	}

	// Step 1: ensure SSH config entry exists.
	if l.SSHConfig == nil {
		return fmt.Errorf(
			"SSH config manager not configured",
		)
	}
	if err := l.SSHConfig.Upsert(pod, sshCfg); err != nil {
		return fmt.Errorf(
			"upsert SSH config: %w", err,
		)
	}

	// Step 2: install remote server (best-effort).
	_ = l.installRemoteServer(ctx, pod.Name, tool)

	// Step 3: build and exec the open command.
	args := l.buildArgs(tool, pod.Name, opts.ExtraArgs)
	return l.Runner.Interactive(
		ctx, tool.Binary, args...,
	)
}

// installRemoteServer runs tool-specific remote server
// setup over SSH. Failures are non-fatal.
func (l *RemoteIDELauncher) installRemoteServer(
	ctx context.Context,
	podName string,
	tool ToolConfig,
) error {
	host := "pod-" + podName
	switch tool.Name {
	case "vscode", "cursor":
		_, err := l.Runner.Run(
			ctx, "ssh", host,
			"which code-server || true",
		)
		return err
	default:
		return nil
	}
}

// buildArgs expands template placeholders in DefaultArgs
// and appends user extra args.
func (l *RemoteIDELauncher) buildArgs(
	tool ToolConfig,
	podName string,
	extra []string,
) []string {
	args := make([]string, 0,
		len(tool.DefaultArgs)+len(extra),
	)
	for _, a := range tool.DefaultArgs {
		args = append(args,
			strings.ReplaceAll(a, "{{pod}}", podName),
		)
	}
	args = append(args, extra...)
	return args
}
