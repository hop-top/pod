package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
)

// useResult is the structured success document for pod use.
type useResult struct {
	Name   string `json:"name" yaml:"name"`
	ID     string `json:"id" yaml:"id"`
	Active bool   `json:"active" yaml:"active"`
}

func (a *App) newUseCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "use <name>",
		Short: "Set the active pod",
		Long: `Use sets the active pod context. Subsequent commands
that accept an optional name argument will default to this pod.

Reapplying the same name converges: the pod stays active and
the command succeeds. Use --dry-run to preview the switch.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runUse(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runUse(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")
	name := args[0]

	pod, err := findByName(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
	}

	if cli.IsDryRun(cmd) {
		plan := cli.Plan{
			Command: "pod use",
			Args:    map[string]any{"name": pod.Name},
			Effects: []cli.Effect{{
				Kind:       "update",
				Target:     "active-pod",
				Reversible: true,
				Detail:     "set active pod to " + pod.Name,
			}},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	if err := a.Comp.Repo.SetActive(ctx, pod.ID); err != nil {
		return fmt.Errorf("set active pod: %w", err)
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, useResult{
			Name:   pod.Name,
			ID:     pod.ID,
			Active: true,
		})
	default:
		cmd.Printf("Active pod: %s\n", pod.Name)
		return nil
	}
}
