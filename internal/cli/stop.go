package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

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

Without a name argument, operates on the active pod.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runStop(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)
	return cmd
}

func (a *App) runStop(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	var name string
	if len(args) > 0 {
		name = args[0]
	}

	pod, err := resolvePod(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
	}

	// Route through Service.Update so pre_validated +
	// pre_persisted fire BEFORE LifecycleRepository.Update
	// dispatches adapter.Stop. A policy deny aborts the
	// transition with no cloud-side side effect.
	pod.Status = domain.StatusStopped
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("stop pod: %w", err)
	}

	cmd.Printf("Pod %q stopped\n", pod.Name)
	return nil
}
