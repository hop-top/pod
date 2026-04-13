package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/pod/internal/domain"
)

func (a *App) newDestroyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "destroy [name]",
		Short: "Destroy a pod",
		Long: `Destroy tears down a pod and releases its resources.

Without a name argument, operates on the active pod.
Use --force to skip confirmation. Use --keep-storage to
preserve attached volumes.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runDestroy,
	}
	addDestroyFlags(cmd)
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

	adapter, err := a.Comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return err
	}

	opts := domain.DestroyOpts{
		Force:       force,
		KeepStorage: keepStorage,
	}

	if err := adapter.Destroy(ctx, pod.ID, opts); err != nil {
		return fmt.Errorf("destroy pod: %w", err)
	}

	// Update local state.
	now := time.Now().UTC()
	pod.Status = domain.StatusDestroyed
	pod.Active = false
	pod.UpdatedAt = now
	destroyed := now
	pod.DestroyedAt = &destroyed
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("update pod state: %w", err)
	}

	cmd.Printf("Pod %q destroyed\n", pod.Name)
	return nil
}
