package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

func (a *App) newStopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop [name]",
		Short: "Stop a running pod",
		Long: `Stop pauses a running pod. The pod can be resumed with
pod start.

Without a name argument, operates on the active pod.
Use --dry-run to preview the transition without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runStop,
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runStop(cmd *cobra.Command, args []string) error {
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

	if cli.IsDryRun(cmd) {
		plan := cli.Plan{
			Command: "pod stop",
			Args:    map[string]any{"name": pod.Name},
			Effects: []cli.Effect{{
				Kind:       "update",
				Target:     "pod:" + pod.Name,
				Reversible: true,
				Detail:     "status " + pod.Status.String() + " -> stopped",
			}},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	adapter, err := a.Comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return err
	}

	if err := adapter.Stop(ctx, pod.ID); err != nil {
		return fmt.Errorf("stop pod: %w", err)
	}

	// Update local state.
	pod.Status = domain.StatusStopped
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("update pod state: %w", err)
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, toPodDetail(*pod))
	default:
		cmd.Printf("Pod %q stopped\n", pod.Name)
		return nil
	}
}
