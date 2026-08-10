package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// destroyResult is the structured success document for pod destroy.
type destroyResult struct {
	Name      string `json:"name" yaml:"name"`
	ID        string `json:"id" yaml:"id"`
	Destroyed bool   `json:"destroyed" yaml:"destroyed"`
}

func (a *App) newDestroyCmd() *cobra.Command {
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
		RunE: a.runDestroy,
	}
	addDestroyFlags(cmd)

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
		plan := cli.Plan{
			Command: "pod destroy",
			Args:    map[string]any{"name": pod.Name},
			Effects: []cli.Effect{{
				Kind:       "delete",
				Target:     "pod:" + pod.Name,
				Reversible: false,
				Detail:     "tear down via " + pod.Spec.Provider.String(),
			}},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	force, _ := cmd.Flags().GetBool("force")
	keepStorage, _ := cmd.Flags().GetBool("keep-storage")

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
