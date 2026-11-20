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

// stop.go intentionally omits direct adapter.Stop dispatch. Stop
// flows through Service.Update so the policy engine vetoes from
// pre_persisted apply uniformly across Create, Delete, Stop, Start.
// LifecycleRepository.Update detects the status delta and calls
// adapter.Stop on its own — see internal/domain/lifecycle_repo.go.

func (a *App) newStopCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "stop [name]",
		Short: "Stop a running pod",
		Long: `Stop pauses a running pod. The pod can be resumed with
pod start.

Without a name argument, operates on the active pod.
Use --dry-run to preview the transition without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runStop(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)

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
		effects = append(effects, supervisorEffect(pod, false, false)...)
		plan := cli.Plan{
			Command:     "pod stop",
			Args:        map[string]any{"name": pod.Name},
			Effects:     effects,
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	// Teardown goes first: the stack is torn down over the pod's own
	// SSH transport, and once the adapter has stopped the pod there
	// is nothing left to run the stop script on. Stopping a pod
	// whose display teardown failed is still the right outcome —
	// the processes die with the pod either way.
	a.manageDisplay(cmd, pod, false, computeruse.ReasonPodStopped)

	// Opt-in supervisor: down while the pod host is still reachable.
	a.supervisorBeforeStop(cmd, pod)

	// Route through Service.Update so pre_validated +
	// pre_persisted fire BEFORE LifecycleRepository.Update
	// dispatches adapter.Stop. A policy deny aborts the
	// transition with no cloud-side side effect. Spec overrides
	// ride on ctx so provider-scoped config (gcloud's
	// gcp.project) reaches the adapter call inside the repo.
	ctx = domain.WithOverrides(ctx, pod.Spec.Overrides)
	pod.Status = domain.StatusStopped
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("stop pod: %w", err)
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, toPodDetail(*pod))
	default:
		cmd.Printf("Pod %q stopped\n", pod.Name)
		return nil
	}
}
