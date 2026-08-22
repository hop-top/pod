package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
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
		effects := []cli.Effect{{
			Kind:       "update",
			Target:     "pod:" + pod.Name,
			Reversible: true,
			Detail:     "status " + pod.Status.String() + " -> stopped",
		}}
		if pod.Spec.ComputerUse {
			effects = append(effects, cli.Effect{
				Kind:       displayEffectKind,
				Target:     displayTarget(pod.Name),
				Reversible: true,
				Detail: "tear down display stack and close the " +
					"local view forward",
			})
		}
		plan := cli.Plan{
			Command:     "pod stop",
			Args:        map[string]any{"name": pod.Name},
			Effects:     effects,
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	adapter, err := a.Comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return err
	}

	// Teardown goes first: the stack is torn down over the pod's own
	// SSH transport, and once the adapter has stopped the pod there
	// is nothing left to run the stop script on. Stopping a pod
	// whose display teardown failed is still the right outcome —
	// the processes die with the pod either way.
	a.manageDisplay(cmd, pod, false, computeruse.ReasonPodStopped)

	// The adapter receives only the id; spec overrides ride on
	// ctx so provider-scoped config (gcloud's gcp.project)
	// reaches the mutation.
	if err := adapter.Stop(
		domain.WithOverrides(ctx, pod.Spec.Overrides), pod.ID,
	); err != nil {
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
