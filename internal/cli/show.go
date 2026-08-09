package cli

import (
	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
)

func (a *App) newShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show [name]",
		Short: "Show pod details",
		Long: `Show renders full detail for a single pod in all four
output formats (table, json, yaml, wide).

Without a name argument, shows the active pod.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runShow,
	}

	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runShow(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")

	var name string
	if len(args) > 0 {
		name = args[0]
	}

	pod, err := resolvePod(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
	}

	return renderPod(cmd.OutOrStdout(), format, *pod)
}
