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

// destroyResult is the structured success document for pod destroy.
type destroyResult struct {
	Name      string `json:"name" yaml:"name"`
	ID        string `json:"id" yaml:"id"`
	Destroyed bool   `json:"destroyed" yaml:"destroyed"`
}

func (a *App) newDestroyCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "destroy [name]",
		Short: "Destroy a pod",
		Long: `Destroy tears down a pod and releases its resources.

Without a name argument, operates on the active pod.
Confirmation is gated by the global --confirm flag
(auto|yes|no|prompt; shown with --help-all): prompts on a
TTY, refuses on non-TTY. Use --force to skip confirmation
(it implies --confirm=yes). Use --keep-storage to preserve
attached volumes. Use --dry-run to preview the teardown
without touching anything.`,
		Args: cobra.MaximumNArgs(1),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			// Bridge --force to --confirm=yes before kit's policy
			// gate evaluates inside the wrapped RunE.
			force, _ := cmd.Flags().GetBool("force")
			return bridgeForceToConfirm(cmd, force)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runDestroy(cmd, args)
		},
	}
	addDestroyFlags(cmd)
	addNoteFlag(cmd, &note)

	cli.SetSideEffect(cmd, cli.SideEffectDestructive)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runDestroy(cmd *cobra.Command, args []string) error {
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

	// Dry-run: emit a structured plan and touch nothing.
	if cli.IsDryRun(cmd) {
		effects := []cli.Effect{{
			Kind:       "delete",
			Target:     "pod:" + pod.Name,
			Reversible: false,
			Detail:     "tear down via " + pod.Spec.Provider.String(),
		}}
		if pod.Spec.ComputerUse {
			effects = append(effects, cli.Effect{
				Kind:       "delete",
				Target:     displayTarget(pod.Name),
				Reversible: false,
				Detail: "tear down display stack and drop the " +
					"local viewer session",
			})
		}
		effects = append(effects, supervisorDestroyEffect(pod)...)
		plan := cli.Plan{
			Command:     "pod destroy",
			Args:        map[string]any{"name": pod.Name},
			Effects:     effects,
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	force, _ := cmd.Flags().GetBool("force")
	keepStorage, _ := cmd.Flags().GetBool("keep-storage")

	// Teardown precedes the cloud delete for the same reason it does
	// on stop — the stop script needs the pod's transport — and
	// carries the extra duty of clearing the local viewer session.
	// Nothing else ever will: once the pod row is gone, a surviving
	// session record names a pod that cannot be resolved, and the
	// tunnel it describes has no owner left to close it.
	a.manageDisplay(cmd, pod, false, computeruse.ReasonPodDestroyed)

	// Opt-in supervisor: release the bridge helper, registry entry
	// and token files while the pod is still resolvable, so no entry
	// outlives it. Volumes follow the existing destroy semantics.
	a.supervisorBeforeDestroy(cmd, pod)

	// Route through Service.Delete so pre_validated and
	// pre_persisted fire BEFORE LifecycleRepository.Delete
	// invokes the adapter's cloud teardown. DestroyOpts ride on
	// ctx because kit's Delete signature is (ctx, id).
	opts := domain.DestroyOpts{
		Force:       force,
		KeepStorage: keepStorage,
	}
	ctx = domain.WithDestroyOpts(ctx, opts)
	if err := a.Comp.Service.Delete(ctx, pod.ID); err != nil {
		return fmt.Errorf("destroy pod: %w", err)
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, destroyResult{
			Name:      pod.Name,
			ID:        pod.ID,
			Destroyed: true,
		})
	default:
		cmd.Printf("Pod %q destroyed\n", pod.Name)
		return nil
	}
}
