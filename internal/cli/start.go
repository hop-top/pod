package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/pod/internal/domain"
)

func (a *App) newStartCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "start [name]",
		Short: "Start a stopped pod",
		Long: `Start resumes a previously stopped pod.

Without a name argument, operates on the active pod.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runStart(cmd, args)
		},
	}
	addNoteFlag(cmd, &note)
	return cmd
}

func (a *App) runStart(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()

	var name string
	if len(args) > 0 {
		name = args[0]
	}

	pod, err := resolvePod(ctx, a.Comp.Repo, name)
	if err != nil {
		return err
	}

	adapter, err := a.Comp.Registry.Get(pod.Spec.Provider)
	if err != nil {
		return err
	}

	if _, err := adapter.Start(ctx, pod.ID); err != nil {
		return fmt.Errorf("start pod: %w", err)
	}

	// Update local state.
	pod.Status = domain.StatusRunning
	pod.UpdatedAt = time.Now().UTC()
	if err := a.Comp.Service.Update(ctx, pod); err != nil {
		return fmt.Errorf("update pod state: %w", err)
	}

	cmd.Printf("Pod %q started\n", pod.Name)
	return nil
}
