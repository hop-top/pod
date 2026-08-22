package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

func (a *App) newStartCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "start [name]",
		Short: "Start a stopped pod",
		Long: `Start resumes a previously stopped pod.

Without a name argument, operates on the active pod.
Use --dry-run to preview the transition without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runStart,
	}

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runStart(cmd *cobra.Command, args []string) error {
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
			Detail:     "status " + pod.Status.String() + " -> running",
		}}
		// A preview that omits the display stack understates what
		// the real run does. The effect is listed from the spec
		// alone — resolving the transport to learn whether the
		// stack is skippable would mean connecting to the pod, and
		// a dry run touches nothing.
		if pod.Spec.ComputerUse {
			effects = append(effects, cli.Effect{
				Kind:       displayEffectKind,
				Target:     displayTarget(pod.Name),
				Reversible: true,
				Detail: "bring up display stack and open the " +
					"local view forward",
			})
		}
		plan := cli.Plan{
			Command:     "pod start",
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

	// The adapter receives only the id; spec overrides ride on
	// ctx so provider-scoped config (gcloud's gcp.project)
	// reaches the mutation.
	if _, err := adapter.Start(
		domain.WithOverrides(ctx, pod.Spec.Overrides), pod.ID,
	); err != nil {
		return fmt.Errorf("start pod: %w", err)
	}

	// Update local state.
	pod.Status = domain.StatusRunning
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("update pod state: %w", err)
	}

	// Pod has no daemon, so the idle timeout is enforced by whoever
	// walks past. `start` is that walker: it is already doing
	// computer-use work, it already tolerates SSH round-trips, and it
	// is the verb a user runs when they come back to a machine whose
	// viewers have been sitting idle. The sweep runs before this pod's
	// own stack so a stale record for it is cleared rather than reused
	// (US-0123 scenarios 3 and 4); a session that is actually live is
	// not idle and so is never in the sweep's reach.
	a.reapIdleDisplays(cmd)

	// The display stack rides the pod up. It runs after the pod is
	// persisted as running, so the transport it resolves is the one
	// the adapter just started, and it never changes the outcome of
	// the start itself.
	a.manageDisplay(cmd, pod, true, "")

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, toPodDetail(*pod))
	default:
		cmd.Printf("Pod %q started\n", pod.Name)
		return nil
	}
}
