package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"hop.top/pod/internal/domain"
)

func (a *App) newDestroyCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "destroy [name]",
		Short: "Destroy a pod",
		Long: `Destroy tears down a pod and releases its resources.

Without a name argument, operates on the active pod.
Use --force to skip confirmation. Use --keep-storage to
preserve attached volumes.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runDestroy(cmd, args)
		},
	}
	addDestroyFlags(cmd)
	addNoteFlag(cmd, &note)
	return cmd
}

func (a *App) runDestroy(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	var name string
	if len(args) > 0 {
		name = args[0]
	}

	pod, err := resolvePod(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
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

	cmd.Printf("Pod %q destroyed\n", pod.Name)
	return nil
}
