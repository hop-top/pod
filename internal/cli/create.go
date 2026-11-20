package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/spec"
)

func (a *App) newCreateCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "create [name]",
		Short: "Create a new pod",
		Long: `Create provisions a new pod using the configured provider.

Reads configuration from a pod.yaml spec file (-f/--file) and/or
CLI flags. Flags override spec file values.

Use --dry-run to preview the plan without provisioning. Creating
a name that already exists is a conflict (exit 4).`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runCreate(cmd, args)
		},
	}
	addSpecFlags(cmd)
	addNoteFlag(cmd, &note)

	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyNo)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runCreate(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	format := a.Root.Viper.GetString("format")

	// Start with spec file if provided.
	var base *domain.PodSpec
	var providerFromSpec bool
	specFile, _ := cmd.Flags().GetString("file")
	if specFile != "" {
		res, err := spec.Load(specFile)
		if err != nil {
			return err
		}
		base = res.Spec
		providerFromSpec = res.ProviderSet
	}
	if base == nil {
		base = &domain.PodSpec{}
	}

	// Overlay CLI flags.
	flags := specFromFlags(cmd, args)
	spec.Merge(base, flags)

	// Resolve provider: explicit --provider flag wins, then
	// spec file value, then registry default.
	providerFlag, _ := cmd.Flags().GetString("provider")
	switch {
	case providerFlag != "":
		p, err := domain.ParsePodProvider(providerFlag)
		if err != nil {
			return err
		}
		base.Provider = p
	case providerFromSpec:
		// Provider already set from spec file; keep it.
	default:
		adapter, err := a.Comp.Registry.Default()
		if err != nil {
			return fmt.Errorf(
				"no provider specified: %w", err)
		}
		base.Provider = adapter.Provider()
	}

	// The display stack rides an SSH forward, so a provider that
	// cannot tunnel one can never host it. Reject at create time
	// rather than stranding the capability until start.
	if err := validateComputerUse(base); err != nil {
		return err
	}

	// Non-idempotent create: an existing name is a conflict
	// (exit 4), signalled before any cloud call.
	if base.Name != "" {
		if _, err := findByName(ctx, a.Comp.Repo, base.Name); err == nil {
			return &output.Error{
				Code:         output.CodeConflict,
				Message:      fmt.Sprintf("pod %q already exists", base.Name),
				SuggestedFix: "pick another name, or run `pod show " + base.Name + "` to inspect the existing pod",
				ExitCode:     4,
			}
		} else if !isNotFoundEnvelope(err) {
			return err
		}
	}

	// Dry-run: emit a structured plan and write nothing.
	if cli.IsDryRun(cmd) {
		target := base.Name
		if target == "" {
			target = "(generated)"
		}
		if format != output.JSON && format != output.YAML {
			cmd.PrintErrln("Dry run — no resources will be created.")
		}
		planArgs := map[string]any{
			"name":     base.Name,
			"provider": base.Provider.String(),
		}
		if base.Supervisor {
			planArgs["supervisor"] = true
		}
		plan := cli.Plan{
			Command: "pod create",
			Args:    planArgs,
			Effects: []cli.Effect{{
				Kind:       "create",
				Target:     "pod:" + target,
				Reversible: true,
				Detail:     "provision via " + base.Provider.String(),
			}},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	// Verify the adapter is installed before going through the
	// service. The service will dispatch to the adapter inside
	// LifecycleRepository.Create AFTER pre_validated and
	// pre_persisted seams fire — but we want to surface a
	// missing-adapter prompt before any of that.
	if _, err := a.Comp.Registry.Get(base.Provider); err != nil {
		provName := base.Provider.String()
		if PromptAdapterInstall(cmd, provName) {
			if _, err = a.Comp.Registry.Get(base.Provider); err != nil {
				return err
			}
		} else {
			return err
		}
	}

	// Create via the service. The Service publishes pre_validated
	// (raw input) → runs validation → publishes pre_persisted
	// (validated entity) → calls LifecycleRepository.Create which
	// dispatches to the adapter (cloud) and then persists to
	// SQLite. A pre-event subscriber returning an error vetoes
	// the whole operation BEFORE the adapter is touched.
	pod := &domain.Pod{Spec: *base}
	if err := a.Comp.Service.Create(ctx, pod); err != nil {
		return fmt.Errorf("create pod: %w", err)
	}

	// Set as active.
	if err := a.Comp.Repo.SetActive(ctx, pod.ID); err != nil {
		return fmt.Errorf("set active: %w", err)
	}

	switch format {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), format, toPodDetail(*pod))
	default:
		cmd.Printf("Pod %q created (id=%s)\n", pod.Name, pod.ID)
		return nil
	}
}

// computerUseUnsupported lists providers that cannot host a
// virtual display. E2B sandboxes expose no port forwarding, and
// the daytona sandbox CLI has no forward verb (its ssh takes no
// tunnel flags and preview-url mints a public URL), so on either
// provider the display could never be tunnelled back to a viewer.
var computerUseUnsupported = map[domain.PodProvider]string{
	domain.ProviderE2B: "E2B sandboxes expose no port forwarding",
	domain.ProviderDaytona: "the daytona CLI has no local " +
		"port forwarding",
	// Not "cannot" but "not yet shown to": Runpod's direct SSH
	// endpoint should carry `ssh -L`, but no live pod has ever
	// demonstrated it through this adapter (built without
	// credentials). Honest default per PortForwarder: refuse the
	// viewer rather than mint a URL onto an unproven tunnel.
	domain.ProviderRunpod: "port forwarding on Runpod pods " +
		"has not been measured yet",
}

// validateComputerUse rejects the computer-use capability on
// providers that cannot serve it, as a usage error (exit 2).
func validateComputerUse(s *domain.PodSpec) error {
	if !s.ComputerUse {
		return nil
	}
	reason, bad := computerUseUnsupported[s.Provider]
	if !bad {
		return nil
	}
	name := s.Provider.String()
	return &output.Error{
		Code: output.CodeUsage,
		Message: fmt.Sprintf(
			"computer-use is not supported on provider %q: %s",
			name, reason,
		),
		SuggestedFix: "drop --computer-use and watch the agent " +
			"read-only in terminal mode (`pod launch viewer " +
			"--terminal`), or create the pod on a provider that " +
			"supports port forwarding",
		ExitCode: 2,
	}
}

// specFromFlags extracts a PodSpec from cobra flags and args.
func specFromFlags(cmd *cobra.Command, args []string) *domain.PodSpec {
	s := &domain.PodSpec{}

	if len(args) > 0 {
		s.Name = args[0]
	}
	if v, _ := cmd.Flags().GetString("name"); v != "" {
		s.Name = v
	}
	if v, _ := cmd.Flags().GetString("image"); v != "" {
		s.Image = v
	}
	if v, _ := cmd.Flags().GetInt("cpu"); v > 0 {
		s.CPU = v
	}
	if v, _ := cmd.Flags().GetInt("ram"); v > 0 {
		s.RAM = v
	}
	if v, _ := cmd.Flags().GetInt("disk"); v > 0 {
		s.Disk = v
	}
	if v, _ := cmd.Flags().GetString("gpu"); v != "" {
		s.GPUs.Type = v
	}
	if v, _ := cmd.Flags().GetInt("gpu-count"); v > 0 {
		s.GPUs.Count = v
	}
	if v, _ := cmd.Flags().GetBool("computer-use"); v {
		s.ComputerUse = true
	}
	if v, _ := cmd.Flags().GetBool("supervisor"); v {
		s.Supervisor = true
	}
	if v, _ := cmd.Flags().GetString("region"); v != "" {
		s.Region = v
	}
	if v, _ := cmd.Flags().GetStringSlice("tag"); len(v) > 0 {
		s.Tags = append([]string(nil), v...)
	}
	// Provider is handled separately in runCreate to
	// distinguish "not set" from "set to skypilot" (both
	// are zero value for PodProvider).

	return s
}
