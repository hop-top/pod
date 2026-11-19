package launch

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/ssh"
)

// RemoteAgentLauncher runs an agent harness ON the pod, inside a
// runtime chosen by runtime.Select, and optionally attaches the
// user's terminal to it.
//
// The harness logs in on the pod through its own CLI flow. This
// launcher carries no token, no API key, and no model env to the
// pod; the only thing it sends is the command that starts the
// harness.
type RemoteAgentLauncher struct {
	Runtimes       *runtime.Registry
	Runner         Runner
	DefaultRuntime string
	// Conn is the pod transport. Unused under DryRun.
	Conn domain.Connector
	// Note receives advisory lines (stderr).
	Note func(format string, args ...any)
}

// Launch starts (or reuses) the harness session and reports it.
func (l *RemoteAgentLauncher) Launch(
	ctx context.Context,
	pod *domain.Pod,
	tool ToolConfig,
	opts LaunchOptions,
) (Report, error) {
	session := runtime.SessionName(pod.Name, tool.Name)
	want := opts.Runtime
	if want == "" {
		want = l.DefaultRuntime
	}
	rep := Report{
		Pod: pod.Name, Tool: tool.Name, Session: session,
		DryRun: opts.DryRun,
	}

	if opts.DryRun {
		rep.Runtime = want
		if rep.Runtime == "" {
			rep.Runtime = runtime.AutoName
		}
		rep.Steps = l.plan(tool, rep, opts)
		return rep, nil
	}

	sel, err := runtime.Select(ctx, l.Runtimes, l.Conn, pod, tool.Name, want)
	if err != nil {
		return rep, err
	}
	rt := sel.Runtime
	rep.Runtime = rt.Name()

	sess, err := rt.Prepare(ctx, l.Conn, runtime.Spec{
		Pod:     pod.Name,
		Tool:    tool.Name,
		Binary:  tool.Binary,
		Args:    opts.ExtraArgs,
		Session: session,
	})
	if err != nil {
		return rep, err
	}
	rep.Session = sess.Name
	rep.Reused = sess.Reused

	cfg := l.Conn.SSHConfig()
	if cfg == nil {
		rep.Attach = sess.AttachCmd
		rep.View = sess.ViewCmd
		if l.Note != nil {
			l.Note("pod %q has no SSH transport; run the attach "+
				"command in a shell on the pod host\n", pod.Name)
		}
		return rep, nil
	}
	rep.Attach = sshLine(cfg, sess.AttachCmd)
	rep.View = sshLine(cfg, sess.ViewCmd)

	if opts.Attach && l.Runner != nil {
		rep.Attached = true
		if err := l.Runner.Interactive(
			ctx, "ssh", sshArgs(cfg, sess.AttachCmd)...,
		); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func (l *RemoteAgentLauncher) plan(
	tool ToolConfig, rep Report, opts LaunchOptions,
) []string {
	where := rep.Runtime
	if where == runtime.AutoName {
		where = "auto (" + strings.Join(runtime.AutoOrder, " > ") + ")"
	}
	cmd := strings.TrimSpace(
		tool.Binary + " " + strings.Join(opts.ExtraArgs, " "))
	steps := []string{
		"Resolve pod " + rep.Pod,
		"Select runtime: " + where,
		fmt.Sprintf("Check %s exists in the runtime (no install)", tool.Binary),
		fmt.Sprintf("Start session %s running: %s", rep.Session, cmd),
	}
	if opts.Attach {
		return append(steps, "Attach this terminal over SSH")
	}
	return append(steps, "Print the attach and view commands")
}

// sshArgs builds the argv for an interactive ssh to the pod host
// running remoteCmd under a tty.
func sshArgs(cfg *domain.SSHConfig, remoteCmd string) []string {
	args := []string{"-t"}
	args = append(args, ssh.BaseArgs(cfg)...)
	return append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host), remoteCmd)
}

// sshLine renders sshArgs as a command line for the user.
func sshLine(cfg *domain.SSHConfig, remoteCmd string) string {
	a := sshArgs(cfg, remoteCmd)
	a[len(a)-1] = runtime.Quote(a[len(a)-1])
	return "ssh " + strings.Join(a, " ")
}
