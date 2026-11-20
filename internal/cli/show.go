package cli

import (
	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/pod/internal/domain"
)

func (a *App) newShowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show [name]",
		Short: "Show pod details",
		Long: `Show renders full detail for a single pod in all four
output formats (table, json, yaml, wide).

Without a name argument, shows the active pod.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runShow,
	}

	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runShow(cmd *cobra.Command, args []string) error {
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

	return renderPodView(
		cmd.OutOrStdout(), format, *pod, a.viewURL(pod),
		a.supervisorBriefFor(cmd, pod),
	)
}

// viewURL returns the local view URL for a pod with a live viewer
// session, or "" when there is none.
//
// It reads recorded state and nothing else: no tunnel is opened, no
// stack is started, and no browser is launched, because `show` is a
// read leaf and reporting the URL is inspection, not action
// (ADR-008, ADR-014). A store that cannot be read is reported as "no
// URL" rather than failing the whole command — the pod's own detail
// is still worth printing.
func (a *App) viewURL(pod *domain.Pod) string {
	if pod == nil || !pod.Spec.ComputerUse {
		return ""
	}
	store, err := a.sessionStore()
	if err != nil {
		return ""
	}
	sess, err := store.Get(pod.ID)
	if err != nil {
		return ""
	}
	return sess.ViewURL()
}
