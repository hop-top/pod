package cli

import (
	"github.com/spf13/cobra"

	kitdomain "hop.top/kit/go/runtime/domain"
)

func (a *App) newPsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ps",
		Short: "List pods",
		Long: `List all known pods with name, provider, GPU, and status.

Output defaults to table format. Use --format to switch to
json, yaml, or wide.`,
		Args: cobra.NoArgs,
		RunE: a.runPs,
	}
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
