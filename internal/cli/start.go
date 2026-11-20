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
	var note string
	cmd := &cobra.Command{
		Use:   "start [name]",
		Short: "Start a stopped pod",
		Long: `Start resumes a previously stopped pod.

Without a name argument, operates on the active pod.

--recreate (pods created with --supervisor only) removes the stopped
supervisor container before it comes up, so it is created again on the
configured image; volumes are kept and a running supervisor is refused.
Use --dry-run to preview the transition without executing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runStart(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)
	addRecreateFlag(cmd)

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

	recreate, _ := cmd.Flags().GetBool("recreate")
	if recreate && !supervisorOn(pod) {
		return usageErr(
			fmt.Sprintf("--recreate needs a pod with the session supervisor, and %q has none", pod.Name),
			"create the pod with --supervisor, or run `pod supervisor up --recreate`")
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
		effects = append(effects, supervisorEffect(pod, true, recreate)...)
		plan := cli.Plan{
			Command:     "pod start",
			Args:        map[string]any{"name": pod.Name},
			Effects:     effects,
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	// Route through Service.Update so pre_validated +
	// pre_persisted fire BEFORE LifecycleRepository.Update
	// dispatches adapter.Start. A policy deny aborts the
	// transition with no cloud-side side effect. Spec overrides
	// ride on ctx so provider-scoped config (gcloud's
	// gcp.project) reaches the adapter call inside the repo.
	ctx = domain.WithOverrides(ctx, pod.Spec.Overrides)
	pod.Status = domain.StatusRunning
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("start pod: %w", err)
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

	// Opt-in supervisor: brought up after the adapter start, over
	// the transport the adapter just started. Pods without the
	// field never reach it.
	if err := a.supervisorAfterStart(cmd, pod, recreate); err != nil {
		return err
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, toPodDetail(*pod))
	default:
		cmd.Printf("Pod %q started\n", pod.Name)
		return nil
	}
}
