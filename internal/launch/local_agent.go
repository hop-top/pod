package launch

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"hop.top/pod/internal/domain"
)

// PortForwarder abstracts tunnel setup for testability.
type PortForwarder interface {
	Forward(
		ctx context.Context,
		localPort, remotePort int,
	) (io.Closer, error)
}

// LocalAgentLauncher handles local-agent tool launches:
// port forward, set env vars, spawn process.
type LocalAgentLauncher struct {
	Runner    Runner
	Forwarder PortForwarder
}

// Launch starts a local agent tool connected to the pod.
func (l *LocalAgentLauncher) Launch(
	ctx context.Context,
	_ *domain.Pod,
	target ResolvedTarget,
	tool ToolConfig,
	opts LaunchOptions,
) error {
	if target.Port == 0 {
		return fmt.Errorf(
			"no model port resolved; " +
				"deploy a model first or use --model",
		)
	}

	port := target.Port
	if len(tool.Ports) > 0 {
		port = tool.Ports[0]
	}

	// Step 1: forward port.
	if l.Forwarder == nil {
		return fmt.Errorf(
			"port forwarder not configured",
		)
	}
	closer, err := l.Forwarder.Forward(
		ctx, port, target.Port,
	)
	if err != nil {
		return fmt.Errorf("port forward: %w", err)
	}
	defer closer.Close()

	// Step 2: build env vars.
	env := l.buildEnv(tool, port, target.APIKey)

	// Step 3: build args and spawn.
	args := l.buildArgs(tool, port, opts.ExtraArgs)
	return l.Runner.RunWithEnv(
		ctx, env, tool.Binary, args...,
	)
}

// buildEnv expands template placeholders in tool EnvVars.
func (l *LocalAgentLauncher) buildEnv(
	tool ToolConfig,
	port int,
	apiKey string,
) []string {
	env := make([]string, 0, len(tool.EnvVars))
	portStr := strconv.Itoa(port)
	for k, v := range tool.EnvVars {
		v = strings.ReplaceAll(v, "{{port}}", portStr)
		v = strings.ReplaceAll(v, "{{api_key}}", apiKey)
		env = append(env, k+"="+v)
	}
	return env
}

// buildArgs expands template placeholders in DefaultArgs
// and appends user extra args.
func (l *LocalAgentLauncher) buildArgs(
	tool ToolConfig,
	port int,
	extra []string,
) []string {
	portStr := strconv.Itoa(port)
	args := make([]string, 0,
		len(tool.DefaultArgs)+len(extra),
	)
	for _, a := range tool.DefaultArgs {
		args = append(args,
			strings.ReplaceAll(a, "{{port}}", portStr),
		)
	}
	args = append(args, extra...)
	return args
}
