package launch

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"hop.top/pod/internal/computeruse"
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
	// Out receives the display note on stderr. Nil silences it.
	Out func(format string, args ...any)
}

// DisplayScopeNote is the standing limitation `pod launch <agent>`
// reports on a computer-use pod.
//
// A local agent runs on the user's own machine. The pod's framebuffer
// lives on the pod, reachable only through the SSH forward, and X has
// no way for a process here to draw on a server there without a
// transport nobody has asked for. Exporting the pod's DISPLAY into a
// locally spawned process would be worse than doing nothing: `:1` on
// the user's laptop names the user's own X server, so the agent would
// silently draw on the wrong screen or fail with a connection error
// that names neither machine.
//
// So the honest thing is to say it. Only a tool already executing on
// the pod inherits the pod's display; a local agent gets the model
// port and nothing else.
//
// Running a process on the pod under that DISPLAY is no longer a shape
// pod lacks: computeruse.DisplayRunner starts one over
// domain.Connector.Exec, detached, with the live stack's DISPLAY
// exported. It is an internal API rather than a launch tool, so this
// note still stands for `pod launch <agent>` — that verb spawns
// locally and always will. What changed is that the limitation is now
// the verb's, not pod's.
const DisplayScopeNote = "this pod carries a display, but %q runs on " +
	"your machine and cannot draw on it — only tools running on the " +
	"pod inherit DISPLAY=%s; watch the pod's own display with " +
	"`pod launch viewer`"

// Launch starts a local agent tool connected to the pod.
func (l *LocalAgentLauncher) Launch(
	ctx context.Context,
	pod *domain.Pod,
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

	// Step 2: build env vars. The pod's DISPLAY is deliberately not
	// among them — see DisplayScopeNote.
	l.noteDisplayScope(pod, tool)
	env := l.buildEnv(tool, port, target.APIKey)

	// Step 3: build args and spawn.
	args := l.buildArgs(tool, port, opts.ExtraArgs)
	return l.Runner.RunWithEnv(
		ctx, env, tool.Binary, args...,
	)
}

// noteDisplayScope tells the user, once, that the agent they just
// launched cannot drive the pod's display.
//
// It fires only on a pod that declares computer-use, because that is
// the only pod whose user has reason to expect otherwise. On every
// other pod there is no display to be confused about and the note
// would be noise.
func (l *LocalAgentLauncher) noteDisplayScope(
	pod *domain.Pod, tool ToolConfig,
) {
	if l.Out == nil || pod == nil || !pod.Spec.ComputerUse {
		return
	}
	// DefaultDisplay is what `pod start` provisions; the note names
	// it so the value the user sees is the value a pod-side process
	// would actually get.
	stack := computeruse.Stack{Display: computeruse.DefaultDisplay}
	l.Out(DisplayScopeNote+"\n", tool.Name, stack.DisplayEnv())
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
