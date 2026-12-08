// Package cli implements the pod command-line interface using
// kit/cli. All cloud operations go through PodService.
package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"hop.top/kit/go/runtime/policy"
)

// noteFlagUsage is the canonical help string for --note|-n on
// every state-changing subcommand. Mirrors wsm's wording so
// docs/cli reference render the same flag row across tools.
const noteFlagUsage = "Reason note (recorded for audit; " +
	"future policies may require it)"

// addNoteFlag registers --note|-n on cmd, binding it to *note.
// State-changing subcommands MUST register this flag and stuff
// the value into ctx via withNoteCtx BEFORE calling into the
// domain.Service so kit/runtime/policy can read it during the
// pre_validated / pre_persisted veto seams.
func addNoteFlag(cmd *cobra.Command, note *string) {
	cmd.Flags().StringVarP(note, "note", "n", "", noteFlagUsage)
}

// withNoteCtx attaches a non-empty --note value to ctx via
// policy.ContextAttrsKey so the runtime policy engine sees it
// in the 'context' CEL binding. Empty notes pass ctx through
// untouched: the engine still synthesises {note:""} so rules
// that demand a note will deny without ambiguity.
func withNoteCtx(ctx context.Context, note string) context.Context {
	if note == "" {
		return ctx
	}
	return context.WithValue(ctx, policy.ContextAttrsKey, map[string]any{
		"note": note,
	})
}

// addSpecFlags registers create-time pod spec flags on cmd.
// Dry-run is NOT registered here: kit's global persistent
// --dry-run (ADR-0020) is inherited by every subcommand.
func addSpecFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("file", "f", "",
		"Path to pod.yaml spec file")
	cmd.Flags().String("name", "",
		"Pod name (overrides spec file)")
	cmd.Flags().String("provider", "",
		"Compute provider (skypilot, ssh, mock, daytona, "+
			"e2b, docker, digitalocean, hetzner, gcp, aws, "+
			"runloop, sprites, runpod, modal, exedev, "+
			"openshell)")
	cmd.Flags().String("image", "",
		"Container image")
	cmd.Flags().Int("cpu", 0,
		"Number of vCPUs")
	cmd.Flags().Int("ram", 0,
		"RAM in GB")
	cmd.Flags().Int("disk", 0,
		"Disk size in GB")
	cmd.Flags().String("gpu", "",
		"GPU type (e.g. A100, H100)")
	cmd.Flags().Int("gpu-count", 0,
		"Number of GPUs")
	cmd.Flags().Bool("computer-use", false,
		"Provision a virtual display an agent can drive")
	cmd.Flags().Bool("supervisor", false,
		"Opt in: start/stop/destroy manage the session supervisor "+
			"(devcontainer runtime)")
	cmd.Flags().String("region", "",
		"Region for the pod (provider-specific)")
	cmd.Flags().StringSlice("tag", nil,
		"Pod tag (repeatable, e.g. --tag prod --tag staging)")
}

// addDestroyFlags registers destroy-specific flags.
func addDestroyFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("force", false,
		"Force destroy without confirmation (implies --confirm=yes)")
	cmd.Flags().Bool("keep-storage", false,
		"Preserve attached storage volumes")
}

// bridgeForceToConfirm wires --force to kit's global --confirm=yes so
// the policy gate (wrapPolicyRunE → gateConfirm) accepts the
// invocation. Must run from PreRunE: cobra fires it after flag
// parsing and before the policy-wrapped RunE, so the gate resolves
// the bridged value. When force is false this is a no-op and kit's
// gate falls back to the resolved confirm mode (prompt on a TTY,
// refuse on non-TTY).
//
// The flag keeps its adapter semantics independently: runDestroy
// still forwards it to the adapter via DestroyOpts.Force.
//
// Idempotent: re-bridging rewrites the same value.
func bridgeForceToConfirm(cmd *cobra.Command, force bool) error {
	if !force {
		return nil
	}
	// The persistent --confirm flag lives on kit's root; walk up.
	for c := cmd; c != nil; c = c.Parent() {
		if f := c.PersistentFlags().Lookup("confirm"); f != nil {
			if err := f.Value.Set("yes"); err != nil {
				return fmt.Errorf("bridge --force to --confirm=yes: %w", err)
			}
			f.Changed = true
			break
		}
	}
	return nil
}
