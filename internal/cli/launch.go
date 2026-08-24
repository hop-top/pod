package cli

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"

	kitcli "hop.top/kit/go/console/cli"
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

For local agents (claude, codex, aider, opencode): forwards
the model port, sets env vars, and spawns the process.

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
	dryRun := kitcli.IsDryRun(cmd)

	svc := a.launchService(cmd)

	extra := argsAfterDash(cmd)

	return svc.Launch(ctx, launch.LaunchOptions{
		Tool:      tool,
		PodName:   podName,
		ModelName: modelName,
		DryRun:    dryRun,
		ExtraArgs: extra,
		Viewer: launch.ViewerOptions{
			Terminal: terminal,
			NoOpen:   noOpen,
		},
	})
}

func (a *App) listTools(cmd *cobra.Command) error {
	svc := a.launchService(cmd)
	tools := svc.ListTools()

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
	// Notes land on stderr: stdout carries the verb's own result, and
	// a JSON consumer parses stdout.
	svc.Note = func(format string, args ...any) {
		cmd.PrintErrf(format, args...)
	}
	return svc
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
	conn, err := adapter.Connect(context.Background(), pod.ID)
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
