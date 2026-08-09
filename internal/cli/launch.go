package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	kitcli "hop.top/kit/go/console/cli"
	"hop.top/pod/internal/launch"
	"hop.top/pod/internal/model"
)

func (a *App) newLaunchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "launch [tool]",
		Short: "Attach a dev tool to a running pod",
		Long: `Launch connects a development tool to a pod+model.

For remote IDEs (vscode, cursor, jetbrains, zed): updates
SSH config, installs remote server, and opens the IDE.

For local agents (claude, codex, aider, opencode): forwards
the model port, sets env vars, and spawns the process.

Use --dry-run to preview steps without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runLaunch,
	}

	cmd.Flags().String(
		"model", "",
		"target model name (resolves pod automatically)",
	)
	cmd.Flags().String(
		"pod", "",
		"explicit pod name",
	)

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
	dryRun := kitcli.IsDryRun(cmd)

	svc := a.launchService()

	extra := argsAfterDash(cmd)

	return svc.Launch(ctx, launch.LaunchOptions{
		Tool:      tool,
		PodName:   podName,
		ModelName: modelName,
		DryRun:    dryRun,
		ExtraArgs: extra,
	})
}

func (a *App) listTools(cmd *cobra.Command) error {
	svc := a.launchService()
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

func (a *App) launchService() *launch.Service {
	return launch.NewService(
		a.Comp.Repo,
		a.modelLister(),
		launch.DefaultRunner{},
		nil, // SSH config — wired when ssh-remote ready
		nil, // port forwarder — wired when available
	)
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
