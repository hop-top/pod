package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
)

// version is set at build time via ldflags.
var version = "dev"

// App holds the wired CLI root and domain components.
type App struct {
	Root *cli.Root
	Comp *domain.Components
}

// New creates the CLI application, wiring all commands to
// the given domain components.
func New(comp *domain.Components) *App {
	root := cli.New(cli.Config{
		Name:    "pod",
		Version: version,
		Short:   "GPU pod lifecycle manager",
		Accent:  "#7ED957",
	})

	app := &App{Root: root, Comp: comp}
	app.register()
	return app
}

// register adds all subcommands and aliases.
func (a *App) register() {
	createCmd := a.newCreateCmd()
	destroyCmd := a.newDestroyCmd()
	psCmd := a.newPsCmd()
	showCmd := a.newShowCmd()
	startCmd := a.newStartCmd()
	stopCmd := a.newStopCmd()
	useCmd := a.newUseCmd()

	launchCmd := a.newLaunchCmd()
	agentCmd := a.newAgentCmd()

	a.Root.Cmd.AddCommand(
		createCmd,
		destroyCmd,
		psCmd,
		showCmd,
		startCmd,
		stopCmd,
		useCmd,
		a.newAdapterCmd(),
		launchCmd,
		agentCmd,
	)

	// Aliases per spec.
	aliases := map[string]*cobra.Command{
		"new":     createCmd,
		"add":     createCmd,
		"rm":      destroyCmd,
		"del":     destroyCmd,
		"ls":      psCmd,
		"list":    psCmd,
		"info":    showCmd,
		"inspect": showCmd,
		"up":      startCmd,
		"resume":  startCmd,
		"down":    stopCmd,
		"halt":    stopCmd,
		"switch":  useCmd,
		"ctx":     useCmd,
	}
	for name, cmd := range aliases {
		_ = a.Root.Alias(name, cmd)
	}

	// Implicit SSH dispatch: if first arg matches a known
	// pod name, delegate to SSH. For now, print guidance
	// since ssh-remote track is out of scope.
	a.Root.Cmd.Args = cobra.ArbitraryArgs
	a.Root.Cmd.RunE = a.implicitSSH
}

// implicitSSH checks if the first positional arg is a pod
// name; if so, prints SSH guidance (actual SSH in ssh-remote
// track).
func (a *App) implicitSSH(
	cmd *cobra.Command,
	args []string,
) error {
	if len(args) == 0 {
		return cmd.Help()
	}

	name := args[0]
	ctx := cmd.Context()
	pod, err := findByName(ctx, a.Comp.Repo, name)
	if err != nil {
		if errors.Is(err, kitdomain.ErrNotFound) {
			return cmd.Help()
		}
		return err
	}

	cmd.Printf("SSH into pod %q (id=%s) — "+
		"requires ssh-remote track.\n"+
		"Run: pod show %s\n",
		pod.Name, pod.ID, pod.Name)
	return nil
}
