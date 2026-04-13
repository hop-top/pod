package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func (a *App) newUseCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "use <name>",
		Short: "Set the active pod",
		Long: `Use sets the active pod context. Subsequent commands
that accept an optional name argument will default to this pod.`,
		Args: cobra.ExactArgs(1),
		RunE: a.runUse,
	}
}

func (a *App) runUse(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	name := args[0]

	pod, err := findByName(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
	}

	if err := a.Comp.Repo.SetActive(ctx, pod.ID); err != nil {
		return fmt.Errorf("set active pod: %w", err)
	}

	cmd.Printf("Active pod: %s\n", pod.Name)
	return nil
}
