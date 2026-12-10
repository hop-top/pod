package cli

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/launch"
	"hop.top/pod/internal/runtime"
)

// version is set at build time via ldflags.
var version = "dev"

// formatWide is the pod-specific table variant with extra columns.
// It extends kit's formatter registry for list/show style leaves.
const formatWide = "wide"

func init() { output.Default.Register(wideFormatter{}) }

// wideFormatter registers "wide" with kit so the root --format
// validation accepts it. Leaves render the wide columns themselves
// before reaching Render; the fallback is the plain table.
type wideFormatter struct{}

func (wideFormatter) Key() string                  { return formatWide }
func (wideFormatter) Extensions() []string         { return nil }
func (wideFormatter) Options() []output.OptionSpec { return nil }
func (wideFormatter) Render(w io.Writer, data any, o output.Options, cols []string) error {
	f, _ := output.Default.Lookup(output.Table)
	return f.Render(w, data, o, cols)
}

// App holds the wired CLI root and domain components.
type App struct {
	Root *cli.Root
	Comp *domain.Components

	// Sessions overrides the viewer session store. Nil resolves
	// the XDG-backed default on first use.
	Sessions *computeruse.SessionStore
	// Browser overrides the URL opener `pod launch viewer` uses.
	// Nil resolves the platform handler. Tests set it so the suite
	// never launches a real browser.
	Browser launch.BrowserOpener
	// Secrets overrides the declared-secret store. Nil resolves the
	// XDG state default.
	Secrets *runtime.SecretStore
	// SecretHost overrides how `pod secret` reaches a pod's sandbox.
	// Nil resolves the pod's connector and the named runtime.
	SecretHost SecretHost
	// Supervisor overrides the service `pod supervisor` and the opt-in
	// lifecycle hooks drive. Nil builds the real SupervisorService.
	Supervisor SupervisorOps
}

// New creates the CLI application, wiring all commands to
// the given domain components.
func New(comp *domain.Components) *App {
	// WithStatus mounts kit's reserved `pod status` subcommand: the
	// state-transparency leaf that reports config discovery, env,
	// and runtime facts as structured data.
	root := cli.New(cli.Config{
		Name:    "pod",
		Version: version,
		Short:   "GPU pod lifecycle manager",
		Accent:  "#7ED957",
		// The cap is 17 depth-1 verbs: lifecycle + capabilities + secret +
		// supervisor + exec/forward/upload/cp process-boundary verbs.
		MaxTopLevelVerbs: 17,
	}, cli.WithStatus(cli.StatusConfig{
		ExtraEnvKeys: []string{"POD_*"},
	}))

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
		a.newExecCmd(),
		a.newForwardCmd(),
		a.newUploadCmd(),
		a.newCpCmd(),
		a.newAdapterCmd(),
		a.newSecretCmd(),
		a.newSupervisorCmd(),
		launchCmd,
		agentCmd,
		a.newCapabilitiesCmd(),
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

	// Flag-parse failures are usage errors (exit 2), and the
	// corrective guidance must ride in Message: the framework-level
	// renderer prints only Code + Message, so guidance parked in
	// SuggestedFix alone would never reach stderr.
	a.Root.Cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		fix := "run `" + cmd.CommandPath() + " --help` for accepted flags"
		return &output.Error{
			Code:         output.CodeUsage,
			Message:      err.Error() + " — " + fix,
			SuggestedFix: fix,
			ExitCode:     2,
		}
	})

	// The declared output contract is closed: a --format value
	// outside the accepted set is refused loudly as a usage error,
	// never silently coerced to the default. Chained in front of
	// kit's own PersistentPreRunE hooks (dry-run policy, progress)
	// so neither contract is lost.
	kitHooks := a.Root.Cmd.PersistentPreRunE
	a.Root.Cmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if err := validateFormatFlag(cmd); err != nil {
			return err
		}
		if kitHooks != nil {
			return kitHooks(cmd, args)
		}
		return nil
	}

	// Implicit SSH dispatch: if first arg matches a known
	// pod name, delegate to SSH. Unmatched names are usage
	// errors, never help-and-exit-0.
	a.Root.Cmd.Args = cobra.ArbitraryArgs
	a.Root.Cmd.RunE = a.implicitSSH

	// After every command is mounted: unmatched positionals on group
	// nodes become usage errors instead of cobra's help-and-exit-0.
	hardenCommandGroups(a.Root.Cmd)
}

// implicitSSH checks if the first positional arg is a pod
// name; if so, prints SSH guidance (actual SSH in ssh-remote
// track). Unknown names are structured usage errors so agents
// see exit 2 rather than help text with exit 0.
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
		if isNotFoundEnvelope(err) {
			fix := "run `pod --help` for commands or `pod ps` to list pods"
			return &output.Error{
				Code:         output.CodeUsage,
				Message:      fmt.Sprintf("unknown command %q for %q — %s", name, "pod", fix),
				SuggestedFix: fix,
				ExitCode:     2,
			}
		}
		return err
	}

	if format := a.Root.Viper.GetString("format"); format == output.JSON ||
		format == output.YAML {
		return output.Render(cmd.OutOrStdout(), format, sshPlaceholder{
			Name: pod.Name,
			ID:   pod.ID,
			Note: "SSH into a pod requires the ssh-remote track",
			Next: "pod show " + pod.Name,
		})
	}

	cmd.Printf("SSH into pod %q (id=%s) — "+
		"requires ssh-remote track.\n"+
		"Run: pod show %s\n",
		pod.Name, pod.ID, pod.Name)
	return nil
}

// sshPlaceholder is the --format json|yaml document of the implicit
// `pod <name>` ssh form until the ssh-remote track lands.
type sshPlaceholder struct {
	Name string `json:"name" yaml:"name"`
	ID   string `json:"id"   yaml:"id"`
	Note string `json:"note" yaml:"note"`
	Next string `json:"next" yaml:"next"`
}

// isNotFoundEnvelope reports whether err unwraps to a structured
// NOT_FOUND envelope.
func isNotFoundEnvelope(err error) bool {
	var ce interface{ AsCLIError() *output.Error }
	if !errors.As(err, &ce) {
		return false
	}
	e := ce.AsCLIError()
	return e != nil && e.Code == output.CodeNotFound
}

// runGroupHelp is the RunE for group nodes: bare invocation renders
// help and succeeds (exit 0).
func runGroupHelp(cmd *cobra.Command, _ []string) error { return cmd.Help() }

// rejectUnknownSubcommand turns unmatched positionals on a group
// command into structured usage errors (exit 2) instead of cobra's
// silent help-and-exit-0.
func rejectUnknownSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	fix := "run `" + cmd.CommandPath() + " --help` to see available commands"
	return &output.Error{
		Code:         output.CodeUsage,
		Message:      fmt.Sprintf("unknown command %q for %q — %s", args[0], cmd.CommandPath(), fix),
		SuggestedFix: fix,
		ExitCode:     2,
	}
}

// hardenCommandGroups walks the mounted tree and, for every non-root
// node with subcommands, keeps the bare invocation on the help path
// while rejecting unmatched positionals as usage errors. Cobra only
// arg-validates runnable commands, so non-runnable groups gain a
// help-rendering RunE. The root is skipped: its ArbitraryArgs feed
// the implicit SSH dispatch, which does its own unknown-name
// rejection.
func hardenCommandGroups(root *cobra.Command) {
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, c := range cmd.Commands() {
			walk(c)
		}
		if cmd == root || !cmd.HasSubCommands() {
			return
		}
		if !cmd.Runnable() {
			cmd.RunE = runGroupHelp
		}
		cmd.Args = rejectUnknownSubcommand
	}
	walk(root)
}

// validateFormatFlag refuses --format values outside kit's formatter
// registry (plus pod's "wide" table variant) with a usage envelope.
// Only explicitly set flags are checked, so the default stays
// untouched.
func validateFormatFlag(cmd *cobra.Command) error {
	f := cmd.Flag("format")
	if f == nil || !f.Changed {
		return nil
	}
	val := f.Value.String()
	if val == "" {
		return nil
	}
	keys := output.Default.Keys()
	sort.Strings(keys)
	for _, k := range keys {
		if val == k {
			return nil
		}
	}
	valid := strings.Join(keys, ", ")
	return &output.Error{
		Code:         output.CodeUsage,
		Message:      fmt.Sprintf("invalid --format %q (valid: %s)", val, valid),
		SuggestedFix: "pass one of: " + valid,
		ExitCode:     2,
	}
}
