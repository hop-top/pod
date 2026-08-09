package cli

import (
	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	kitdomain "hop.top/kit/go/runtime/domain"
)

func (a *App) newPsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ps",
		Short: "List pods",
		Long: `List all known pods with name, provider, GPU, and status.

Output defaults to table format. Use --format to switch to
json, yaml, or wide. An empty result renders an empty JSON
array under --format json, never prose.`,
		Args: cobra.NoArgs,
		RunE: a.runPs,
	}

	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runPs(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")

	pods, err := a.Comp.Service.List(ctx, kitdomain.Query{})
	if err != nil {
		return err
	}

	return renderPods(cmd.OutOrStdout(), format, pods)
}
