package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"

	kitcli "hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/launch"
	"hop.top/pod/internal/model"
	"hop.top/pod/internal/ssh"
)

func (a *App) newLaunchCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "launch [tool]",
		Short: "Attach a dev tool to a running pod",
		Long: `Launch connects a development tool to a pod+model.

For remote IDEs (vscode, cursor, jetbrains, zed): updates
SSH config, installs remote server, and opens the IDE.

For agent harnesses (claude, codex, opencode, aider, pi): runs
the harness ON the pod, in a tmux session inside the selected
runtime, and attaches this terminal. The harness logs in on the
pod with its own CLI flow; pod never carries tokens. Missing
binary on the pod is an error, never a silent install. Re-running
reattaches to the live session.

  --runtime <name>   force devvm, devcontainer or host
                     (default: launch.runtime, else auto:
                     devvm, then devcontainer, then host)
  --local            run the harness on this machine instead:
                     forwards the model port, sets env vars,
                     spawns the process
  --detach           start the session, print attach/view commands

For the viewer: opens the pod's view-only display in a
browser at the forwarded local URL, or attaches read-only to
the agent's tmux session with --terminal.

Use --dry-run to preview steps without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runLaunch(cmd, args)
		},
	}

	cmd.Flags().String(
		"model", "",
		"target model name (resolves pod automatically)",
	)
	cmd.Flags().String(
		"pod", "",
		"explicit pod name",
	)
	cmd.Flags().Bool(
		"local", false,
		"agent: run the harness on this machine (port forward + env + local spawn)",
	)
	cmd.Flags().String(
		"runtime", "",
		"agent: pod-side runtime (auto, host, devvm, devcontainer; default launch.runtime or auto)",
	)
	cmd.Flags().Bool(
		"detach", false,
		"agent: start the pod-side session without attaching; print how to attach and view",
	)
	cmd.Flags().Bool(
		"terminal", false,
		"viewer: attach read-only to the agent's tmux session",
	)
	cmd.Flags().Bool(
		"no-open", false,
		"viewer: print the view URL instead of opening a browser",
	)
	// There is deliberately no viewer --port flag. The forward the
	// view rides is opened by `pod start`, and the viewer never
	// provisions (ADR-014), so a viewer-time port could not bind
	// anything — it would only relabel a URL pointing at a port
	// nothing forwards. `computer-use.port` pins the local port at
	// the one moment the forward is actually opened.
	addNoteFlag(cmd, &note)

	kitcli.SetSideEffect(cmd, kitcli.SideEffectWrite)
	kitcli.SetIdempotency(cmd, kitcli.IdempotencyNo)
	kitcli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runLaunch(
	cmd *cobra.Command,
	args []string,
) error {
	ctx := cmd.Context()

	tool := ""
	if len(args) > 0 {
		tool = args[0]
	}
	if tool == "" {
		tool = a.Root.Viper.GetString("launch.tool")
	}
	if tool == "" {
		return a.listTools(cmd)
	}

	modelName, _ := cmd.Flags().GetString("model")
	podName, _ := cmd.Flags().GetString("pod")
	terminal, _ := cmd.Flags().GetBool("terminal")
	noOpen, _ := cmd.Flags().GetBool("no-open")
	local, _ := cmd.Flags().GetBool("local")
	rtName, _ := cmd.Flags().GetString("runtime")
	detach, _ := cmd.Flags().GetBool("detach")
	dryRun := kitcli.IsDryRun(cmd)
	format := a.Root.Viper.GetString("format")

	svc := a.launchService(cmd)

	extra := argsAfterDash(cmd)

	return svc.Launch(ctx, launch.LaunchOptions{
		Tool:      tool,
		PodName:   podName,
		ModelName: modelName,
		DryRun:    dryRun,
		ExtraArgs: extra,
		Local:     local,
		Runtime:   rtName,
		Attach:    !detach && isTerminalFormat(format) && stdinIsTTY(),
		Viewer: launch.ViewerOptions{
			Terminal: terminal,
			NoOpen:   noOpen,
		},
	})
}

// toolRow is one entry of the `pod launch` tool list.
type toolRow struct {
	Name   string `json:"name"   yaml:"name"`
	Binary string `json:"binary" yaml:"binary"`
	Type   string `json:"type"   yaml:"type"`
}

func (a *App) listTools(cmd *cobra.Command) error {
	svc := a.launchService(cmd)
	tools := svc.ListTools()

	if format := a.Root.Viper.GetString("format"); !isTerminalFormat(format) {
		rows := make([]toolRow, 0, len(tools))
		for _, t := range tools {
			rows = append(rows, toolRow{
				Name: t.Name, Binary: t.Binary, Type: t.Type.String(),
			})
		}
		return output.Render(cmd.OutOrStdout(), format, rows)
	}

	cmd.Println("Available tools:")
	for _, t := range tools {
		cmd.Printf("  %-12s %s (%s)\n",
			t.Name, t.Binary, t.Type,
		)
	}
	cmd.Println()
	cmd.Println("Usage: pod launch <tool> " +
		"[--model <name>] [--pod <name>]")
	return nil
}

// argsAfterDash extracts arguments after -- for
// passthrough to the spawned tool.
func argsAfterDash(cmd *cobra.Command) []string {
	idx := cmd.ArgsLenAtDash()
	if idx < 0 {
		return nil
	}
	all := cmd.Flags().Args()
	if idx >= len(all) {
		return nil
	}
	return all[idx:]
}

func (a *App) launchService(cmd *cobra.Command) *launch.Service {
	svc := launch.NewService(
		a.Comp.Repo,
		a.modelLister(),
		launch.DefaultRunner{},
		nil, // SSH config — wired when ssh-remote ready
		nil, // port forwarder — wired when available
	)
	svc.ViewerLauncher = a.viewerLauncher(cmd)
	svc.DefaultRuntime = a.Root.Viper.GetString("launch.runtime")
	svc.Connect = func(
		ctx context.Context, pod *domain.Pod,
	) (domain.Connector, error) {
		r, err := resolveConnector(ctx, a.Comp, pod.Name)
		if err != nil {
			return nil, err
		}
		return r.Conn, nil
	}
	svc.Report = func(r launch.Report) {
		format := a.Root.Viper.GetString("format")
		if !isTerminalFormat(format) {
			_ = output.Render(cmd.OutOrStdout(), format, r)
			return
		}
		printReport(cmd, r)
	}
	// Notes land on stderr: stdout carries the verb's own result, and
	// a JSON consumer parses stdout.
	svc.Note = func(format string, args ...any) {
		cmd.PrintErrf(format, args...)
	}
	return svc
}

// isTerminalFormat reports whether the output is for a human
// (table/empty), which is the only case that may take the terminal
// over for an interactive attach.
func isTerminalFormat(format string) bool {
	return format == "" || format == "table"
}

func stdinIsTTY() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// printReport renders a pod-side launch for a human. Attached
// sessions print nothing: the harness owns the terminal.
func printReport(cmd *cobra.Command, r launch.Report) {
	if r.DryRun {
		kind := r.Type
		if kind == "" {
			kind = "agent on pod"
		}
		cmd.Printf("Tool: %s (%s)\nPod: %s\n", r.Tool, kind, r.Pod)
		if r.Model != "" {
			cmd.Printf("Model: %s\n", r.Model)
		}
		cmd.Println("Steps:")
		for i, s := range r.Steps {
			cmd.Printf("  %d. %s\n", i+1, s)
		}
		if len(r.ExtraArgs) > 0 {
			cmd.Printf("Extra args: %v\n", r.ExtraArgs)
		}
		return
	}
	if r.Attached {
		return
	}
	verb := "Started"
	if r.Reused {
		verb = "Reusing"
	}
	cmd.Printf("%s %s on pod %q (runtime %s, session %s)\n",
		verb, r.Tool, r.Pod, r.Runtime, r.Session)
	cmd.Printf("  attach: %s\n", r.Attach)
	cmd.Printf("  view:   %s\n", r.View)
}

// viewerLauncher wires the viewer tool. Everything it depends on is
// injected — the session store, the browser opener, the tmux
// manager — so a test can drive every path without opening a browser
// or reaching a pod.
//
// A session store that cannot be resolved yields a nil Sessions,
// which the launcher reports as "no display stack" rather than
// panicking.
func (a *App) viewerLauncher(cmd *cobra.Command) *launch.ViewerLauncher {
	l := &launch.ViewerLauncher{
		Opener: a.browserOpener(),
		Runner: launch.DefaultRunner{},
		Out: func(format string, args ...any) {
			cmd.Printf(format, args...)
		},
	}
	if store, err := a.sessionStore(); err == nil {
		l.Sessions = store
	}

	tmux := ssh.NewTmuxManager(ssh.DefaultRunner{})
	l.Tmux = tmux
	l.TmuxSession = tmux.SessionName
	l.SSHConfig = a.podSSHConfig
	return l
}

// podSSHConfig opens a transport to the pod and returns its SSH
// details, or nil when the pod's adapter carries none. A nil result
// is what the terminal view gates on: the read-only tmux attach is
// an SSH connection and nothing else (ADR-005).
//
// It asks for SSH rather than for forwarding on purpose. The two
// questions came apart once the docker adapter started forwarding
// through socat: docker can serve the GUI view and still has no
// shell to attach tmux over, so answering the GUI's question here
// would have the terminal view claim a transport it cannot use.
func (a *App) podSSHConfig(pod *domain.Pod) *domain.SSHConfig {
	adapter, err := a.Comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return nil
	}
	conn, err := adapter.Connect(domain.WithPod(context.Background(), pod), pod.ID)
	if err != nil || conn == nil {
		return nil
	}
	return conn.SSHConfig()
}

// browserOpener returns the injected opener when a test set one, and
// the real platform opener otherwise. The seam exists so the suite
// never launches a browser.
func (a *App) browserOpener() launch.BrowserOpener {
	if a.Browser != nil {
		return a.Browser
	}
	return systemBrowser{}
}

// sessionStore resolves the viewer session store, honouring
// XDG_STATE_HOME so tests and isolated environments redirect it.
func (a *App) sessionStore() (*computeruse.SessionStore, error) {
	if a.Sessions != nil {
		return a.Sessions, nil
	}
	return computeruse.NewSessionStore("")
}

// systemBrowser opens URLs with the platform's handler.
type systemBrowser struct{}

func (systemBrowser) Open(ctx context.Context, url string) error {
	name, args := browserCommand(url)
	return exec.CommandContext(ctx, name, args...).Run()
}

// browserCommand names the platform's URL handler. Linux's
// xdg-open is the fallback because it is the freedesktop standard
// every desktop environment implements.
func browserCommand(url string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "rundll32", []string{
			"url.dll,FileProtocolHandler", url,
		}
	default:
		return "xdg-open", []string{url}
	}
}

// NOTE: nil SSHConfig and Forwarder are guarded by nil
// checks in RemoteIDELauncher and LocalAgentLauncher.
// They return clear errors until real implementations
// are wired.

// modelLister returns a stub ModelLister. The real
// implementation is wired when model-serve track lands.
func (a *App) modelLister() launch.ModelLister {
	return &stubModelLister{}
}

type stubModelLister struct{}

func (s *stubModelLister) List(
	_ context.Context,
	_ string,
) ([]model.ModelInstance, error) {
	return nil, fmt.Errorf(
		"model listing not yet available; " +
			"deploy model-serve track first",
	)
}
