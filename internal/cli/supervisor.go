package cli

import (
	"context"
	"errors"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
)

// SupervisorOps is what the supervisor verbs and the opt-in lifecycle
// hooks need from runtime.SupervisorService. Tests replace it.
type SupervisorOps interface {
	Start(
		ctx context.Context, rt runtime.Runtime, conn domain.Connector,
		spec runtime.SupervisorSpec,
	) (runtime.SupervisorInfo, error)
	Stop(
		ctx context.Context, rt runtime.Runtime, conn domain.Connector,
		spec runtime.SupervisorSpec,
	) error
	Status(
		ctx context.Context, rt runtime.Runtime, conn domain.Connector,
		spec runtime.SupervisorSpec,
	) (runtime.SupervisorStatus, error)
	Recreate(
		ctx context.Context, rt runtime.Runtime, conn domain.Connector,
		spec runtime.SupervisorSpec,
	) (runtime.RecreateResult, error)
}

// supervisorOps returns the injected service or the real one, whose
// advisory notes go to the command's stderr.
func (a *App) supervisorOps(cmd *cobra.Command) SupervisorOps {
	if a.Supervisor != nil {
		return a.Supervisor
	}
	w := cmd.ErrOrStderr()
	return runtime.NewSupervisorService(runtime.SupervisorConfig{
		Note: func(format string, args ...any) { fmt.Fprintf(w, format, args...) },
	})
}

// supervisorTarget resolves a pod's sandbox through the shared host
// path and attaches the declared secrets the supervisor provisions.
func (a *App) supervisorTarget(
	ctx context.Context, pod, rtName string,
) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error) {
	rt, conn, spec, err := a.sandboxHost(ctx, pod, rtName)
	if err != nil {
		return nil, nil, spec, err
	}
	store, err := a.secretStore()
	if err != nil {
		return nil, nil, spec, err
	}
	if spec.Secrets, err = store.Load(spec.Pod); err != nil {
		return nil, nil, spec, secretErr(err)
	}
	return rt, conn, spec, nil
}

// checkSupervisorRuntime refuses a runtime `pod supervisor` does not
// drive, as a usage error (exit 2). devvm needs hsd installed in the
// VM (pod never installs it); host needs an insecure same-user mode
// pod does not expose here.
func checkSupervisorRuntime(name string) error {
	switch name {
	case runtime.DevcontainerName, runtime.DevvmName:
		return nil
	case runtime.HostName:
		return usageErr(
			"runtime \"host\" is not supported by pod supervisor: it runs the "+
				"supervisor and the harness as one user",
			"use --runtime devcontainer")
	}
	return usageErr(fmt.Sprintf("unknown runtime %q: not supported by pod supervisor", name),
		"use --runtime devcontainer")
}

func addSupervisorRuntimeFlag(cmd *cobra.Command) {
	cmd.Flags().String("runtime", runtime.DevcontainerName,
		"sandbox runtime hosting the supervisor (devcontainer; devvm needs hsd installed in the VM)")
}

// supervisorBrief is the supervisor block `pod show` adds for an
// opted-in pod.
type supervisorBrief struct {
	Enabled  bool   `json:"enabled" yaml:"enabled"`
	Running  bool   `json:"running" yaml:"running"`
	Outdated *bool  `json:"outdated" yaml:"outdated"`
	Error    string `json:"error,omitempty" yaml:"error,omitempty"`
}

// supervisorStatusDoc is the structured result of `pod supervisor
// status`. No token, no secret value: counts, ids and paths only.
type supervisorStatusDoc struct {
	Pod             string `json:"pod" yaml:"pod"`
	Runtime         string `json:"runtime" yaml:"runtime"`
	Instance        string `json:"instance" yaml:"instance"`
	Enabled         bool   `json:"enabled" yaml:"enabled"`
	Exists          bool   `json:"exists" yaml:"exists"`
	Running         bool   `json:"running" yaml:"running"`
	Image           string `json:"image" yaml:"image"`
	ConfiguredImage string `json:"configured_image" yaml:"configured_image"`
	Outdated        *bool  `json:"outdated" yaml:"outdated"`
	Endpoint        string `json:"endpoint" yaml:"endpoint"`
	Registry        bool   `json:"registry" yaml:"registry"`
	BridgePID       int    `json:"bridge_pid" yaml:"bridge_pid"`
	Secrets         int    `json:"secrets_declared" yaml:"secrets_declared"`
}

// supervisorUpDoc is the structured result of `pod supervisor up`.
type supervisorUpDoc struct {
	Pod      string `table:"POD"      json:"pod"      yaml:"pod"`
	Runtime  string `table:"RUNTIME"  json:"runtime"  yaml:"runtime"`
	Instance string `table:"INSTANCE" json:"instance" yaml:"instance"`
	Socket   string `table:"SOCKET"   json:"socket"   yaml:"socket"`
	PID      int    `table:"PID"      json:"pid"      yaml:"pid"`
	Secrets  int    `table:"SECRETS"  json:"secrets_declared" yaml:"secrets_declared"`
}

// supervisorDownDoc is the structured result of `pod supervisor down`.
type supervisorDownDoc struct {
	Pod     string `json:"pod" yaml:"pod"`
	Runtime string `json:"runtime" yaml:"runtime"`
	Stopped bool   `json:"stopped" yaml:"stopped"`
}

func (a *App) newSupervisorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "supervisor",
		Short: "Run and inspect a pod's session supervisor",
		Long: `Supervisor controls the harness session supervisor (hsd) in a
pod's sandbox, independent of the pod's own lifecycle.

  pod supervisor up [pod]       start it, provision declared secrets, bridge it
  pod supervisor down [pod]     stop it and release the local bridge
  pod supervisor status [pod]   running or not, image drift, endpoint

A pod created with --supervisor (or supervisor: true in its spec)
does the same on pod start, pod stop and pod destroy. Without a pod
argument the active pod is used.`,
	}
	cmd.AddCommand(a.newSupervisorUpCmd(), a.newSupervisorDownCmd(),
		a.newSupervisorStatusCmd())
	cli.SetTopLevelVerb(cmd)
	return cmd
}

// addRecreateFlag registers --recreate on the verbs that bring the
// supervisor up.
func addRecreateFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("recreate", false,
		"remove the stopped supervisor container first so it is created "+
			"again on the configured image (volumes are kept; refused while it runs)")
}

func (a *App) newSupervisorUpCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "up [pod]",
		Short: "Start a pod's session supervisor",
		Long: `Up makes sure the supervisor runs: it prepares the harness homes,
starts or reuses the sandbox, waits for ready, provisions the declared
secrets (write-if-absent), mints a token, bridges the socket to a local
0600 socket and publishes the registry entry. Running it again on a
running supervisor is safe.

An existing container is reused whatever its image; when it runs an
older image than the configured one a note says so. --recreate rolls
it onto the configured image: it removes the stopped container (never
a volume: harness homes, hsd state and secrets stay) and creates it
again. A running supervisor is refused: stop it first with
` + "`pod supervisor down`" + `. devcontainer only.

Use --dry-run to print the plan and touch nothing.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runSupervisorUp(cmd, args)
		},
	}
	addSupervisorRuntimeFlag(cmd)
	addRecreateFlag(cmd)
	addNoteFlag(cmd, &note)
	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) newSupervisorDownCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "down [pod]",
		Short: "Stop a pod's session supervisor",
		Long: `Down stops the supervisor sandbox and releases the local bridge,
token and registry entry. Stopping hsd ends its live sessions. The
sandbox container and its volumes stay.

Confirmation is gated by the global --confirm flag (auto|yes|no|
prompt): prompts on a TTY, refuses on non-TTY unless --confirm=yes.
Use --dry-run to preview.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runSupervisorDown(cmd, args)
		},
	}
	addSupervisorRuntimeFlag(cmd)
	addNoteFlag(cmd, &note)
	cli.SetSideEffect(cmd, cli.SideEffectDestructive)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) newSupervisorStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status [pod]",
		Short: "Report a pod's session supervisor state",
		Long: `Status reports whether the supervisor sandbox exists and runs, the
image it was created from against the configured image (outdated:
yes/no, unknown when either image is not on the pod host), the local
endpoint the bridge publishes, the registry entry and the number of
declared secrets. Read-only; never prints a token or a value.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runSupervisorStatus,
	}
	addSupervisorRuntimeFlag(cmd)
	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func firstArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func (a *App) runSupervisorUp(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	rtName, _ := cmd.Flags().GetString("runtime")
	recreate, _ := cmd.Flags().GetBool("recreate")
	if err := checkSupervisorRuntime(rtName); err != nil {
		return err
	}
	if err := checkRecreateRuntime(recreate, rtName); err != nil {
		return err
	}
	pod, err := resolvePod(ctx, a.Comp.Repo, firstArg(args))
	if err != nil {
		return err
	}
	if cli.IsDryRun(cmd) {
		effects := supervisorUpEffects(pod.Name, rtName)
		pargs := map[string]any{"pod": pod.Name, "runtime": rtName}
		if recreate {
			pargs["recreate"] = true
			eff, err := a.recreateEffect(cmd, pod.Name, rtName)
			if err != nil {
				return err
			}
			effects = append([]cli.Effect{eff}, effects...)
		}
		plan := cli.Plan{
			Command:     "pod supervisor up",
			Args:        pargs,
			Effects:     effects,
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(),
			a.Root.Viper.GetString("format"), plan)
	}
	info, spec, err := a.superviseUp(cmd, pod.Name, rtName, recreate)
	if err != nil {
		return err
	}
	return output.Dispatch(cmd, a.Root.Viper, supervisorUpDoc{
		Pod: pod.Name, Runtime: info.Runtime, Instance: info.Instance,
		Socket: info.Socket, PID: info.PID, Secrets: len(spec.Secrets),
	})
}

// checkRecreateRuntime refuses --recreate where only devcontainer has
// a sandbox pod can remove and create again.
func checkRecreateRuntime(recreate bool, rt string) error {
	if recreate && rt != runtime.DevcontainerName {
		return usageErr(
			fmt.Sprintf("--recreate is not supported for runtime %q", rt),
			"use --runtime devcontainer")
	}
	return nil
}

const volumesKept = "volumes kept: harness homes, hsd state, declared secrets"

// recreateEffect is the dry-run line of `supervisor up --recreate`. It
// only inspects (read-only); a running supervisor is refused exactly as
// the real run would, and an unreachable host leaves the ids unknown.
func (a *App) recreateEffect(cmd *cobra.Command, pod, rtName string) (cli.Effect, error) {
	name := runtime.SupervisorSpec{Pod: pod}.Name()
	img, cfg := "unknown", "unknown"
	exists := true
	rt, conn, spec, err := a.sandboxHost(cmd.Context(), pod, rtName)
	if err == nil {
		st, serr := a.supervisorOps(cmd).Status(cmd.Context(), rt, conn, spec)
		if serr == nil {
			if st.Running {
				return cli.Effect{}, runningConflict(name)
			}
			exists = st.Exists
			if st.Image != "" {
				img = st.Image
			}
			if st.ConfiguredImage != "" {
				cfg = st.ConfiguredImage
			}
		}
	}
	detail := "remove the stopped supervisor container " + name +
		" (image " + img + " -> " + cfg + "); " + volumesKept
	if !exists {
		detail = "no supervisor container " + name + " to remove; " + volumesKept
	}
	return cli.Effect{
		Kind: "delete", Target: "container:" + name, Reversible: true,
		Detail: detail,
	}, nil
}

func runningConflict(name string) error {
	return &output.Error{
		Code: output.CodeConflict,
		Message: fmt.Sprintf(
			"supervisor %s is running: recreating it would end its live sessions", name),
		SuggestedFix: "run `pod supervisor down` (or `pod stop`) first, " +
			"then repeat with --recreate",
		ExitCode: 4,
	}
}

// superviseUp is the one start path behind `pod supervisor up` and the
// opt-in `pod start` hook. With recreate it first removes the stopped
// container (the service refuses a running one). Without it a reused
// container on an older image only earns a one-line note.
func (a *App) superviseUp(
	cmd *cobra.Command, pod, rtName string, recreate bool,
) (runtime.SupervisorInfo, runtime.SupervisorSpec, error) {
	rt, conn, spec, err := a.supervisorTarget(cmd.Context(), pod, rtName)
	if err != nil {
		return runtime.SupervisorInfo{}, spec, err
	}
	ops := a.supervisorOps(cmd)
	if recreate {
		res, err := ops.Recreate(cmd.Context(), rt, conn, spec)
		if err != nil {
			return runtime.SupervisorInfo{}, spec, err
		}
		if res.Existed && res.Outdated != nil && !*res.Outdated {
			a.hint(cmd, "note: supervisor image was already current; "+
				"recreated on explicit request\n")
		}
	}
	info, err := ops.Start(cmd.Context(), rt, conn, spec)
	if err == nil && !recreate && info.Outdated != nil && *info.Outdated {
		a.hint(cmd, "note: the supervisor container runs an older image than "+
			"configured; to roll it, run `pod supervisor down` (or `pod stop`), "+
			"then `pod supervisor up --recreate` (or `pod start --recreate`)\n")
	}
	return info, spec, err
}

// hint writes an advisory line to stderr unless --quiet, --no-hints or
// the hints config say otherwise.
func (a *App) hint(cmd *cobra.Command, line string) {
	if output.HintsEnabled(a.Root.Viper) {
		fmt.Fprint(cmd.ErrOrStderr(), line)
	}
}

func supervisorUpEffects(pod, rt string) []cli.Effect {
	return []cli.Effect{
		{Kind: "update", Target: "sandbox:" + pod + "/" + rt, Reversible: true,
			Detail: "prepare harness homes; start or reuse the supervisor " +
				"sandbox; wait for ready"},
		{Kind: "write", Target: "sandbox:" + pod + "/" + rt, Reversible: true,
			Detail: "provision declared secrets (write-if-absent); mint a token"},
		{Kind: "create", Target: "bridge:" + pod, Reversible: true,
			Detail: "local 0600 socket held by a detached helper; registry " +
				"entry published"},
	}
}

func supervisorDownEffects(pod, rt string) []cli.Effect {
	return []cli.Effect{
		{Kind: "delete", Target: "registry:hsd/" + pod + "/" + rt, Reversible: true,
			Detail: "remove the published supervisor endpoint"},
		{Kind: "delete", Target: "bridge:" + pod, Reversible: true,
			Detail: "stop the bridge helper; remove the local socket and token"},
		{Kind: "delete", Target: "sandbox:" + pod + "/" + rt, Reversible: false,
			Detail: "stop the supervisor sandbox: ends live sessions; the " +
				"container and volumes stay"},
	}
}

func (a *App) runSupervisorDown(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	rtName, _ := cmd.Flags().GetString("runtime")
	if err := checkSupervisorRuntime(rtName); err != nil {
		return err
	}
	pod, err := resolvePod(ctx, a.Comp.Repo, firstArg(args))
	if err != nil {
		return err
	}
	if cli.IsDryRun(cmd) {
		plan := cli.Plan{
			Command:     "pod supervisor down",
			Args:        map[string]any{"pod": pod.Name, "runtime": rtName},
			Effects:     supervisorDownEffects(pod.Name, rtName),
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(),
			a.Root.Viper.GetString("format"), plan)
	}
	rt, conn, spec, err := a.sandboxHost(ctx, pod.Name, rtName)
	if err != nil {
		return err
	}
	if err := a.supervisorOps(cmd).Stop(ctx, rt, conn, spec); err != nil {
		return fmt.Errorf("supervisor down: %w", err)
	}
	return output.Dispatch(cmd, a.Root.Viper, supervisorDownDoc{
		Pod: pod.Name, Runtime: rtName, Stopped: true,
	})
}

func (a *App) runSupervisorStatus(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	rtName, _ := cmd.Flags().GetString("runtime")
	if err := checkSupervisorRuntime(rtName); err != nil {
		return err
	}
	pod, err := resolvePod(ctx, a.Comp.Repo, firstArg(args))
	if err != nil {
		return err
	}
	rt, conn, spec, err := a.sandboxHost(ctx, pod.Name, rtName)
	if err != nil {
		return err
	}
	st, err := a.supervisorOps(cmd).Status(ctx, rt, conn, spec)
	if err != nil {
		return err
	}
	store, err := a.secretStore()
	if err != nil {
		return err
	}
	ds, err := store.Load(pod.Name)
	if err != nil {
		return secretErr(err)
	}
	doc := supervisorStatusDoc{
		Pod: pod.Name, Runtime: st.Runtime, Instance: st.Instance,
		Enabled: pod.Spec.Supervisor, Exists: st.Exists, Running: st.Running,
		Image: st.Image, ConfiguredImage: st.ConfiguredImage,
		Outdated: st.Outdated, Endpoint: st.Endpoint, Registry: st.Registry,
		BridgePID: st.BridgePID, Secrets: len(ds),
	}
	switch f := a.Root.Viper.GetString("format"); f {
	case output.JSON, output.YAML:
		return output.Render(cmd.OutOrStdout(), f, doc)
	}
	return renderSupervisorStatus(cmd, doc)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func outdatedStr(o *bool) string {
	if o == nil {
		return "unknown"
	}
	return yesNo(*o)
}

func renderSupervisorStatus(cmd *cobra.Command, d supervisorStatusDoc) error {
	tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	kv := func(k, v string) { fmt.Fprintf(tw, "%s\t%s\n", k, v) }
	state := "stopped"
	switch {
	case d.Running:
		state = "running"
	case !d.Exists:
		state = "absent"
	}
	kv("Pod:", d.Pod)
	kv("Runtime:", d.Runtime)
	kv("Enabled:", yesNo(d.Enabled))
	kv("State:", state)
	kv("Image:", d.Image)
	kv("Configured image:", d.ConfiguredImage)
	kv("Outdated:", outdatedStr(d.Outdated))
	kv("Endpoint:", d.Endpoint)
	kv("Registry entry:", yesNo(d.Registry))
	kv("Declared secrets:", fmt.Sprint(d.Secrets))
	return tw.Flush()
}

// --- opt-in lifecycle hooks ---

// supervisorOn reports whether the pod opted in to the supervisor
// lifecycle.
func supervisorOn(pod *domain.Pod) bool { return pod != nil && pod.Spec.Supervisor }

// supervisorAfterStart brings the supervisor up once the adapter
// started the pod. The pod stays running when this fails: the error
// says so and names the manual retry.
func (a *App) supervisorAfterStart(
	cmd *cobra.Command, pod *domain.Pod, recreate bool,
) error {
	if !supervisorOn(pod) {
		return nil
	}
	if _, _, err := a.superviseUp(cmd, pod.Name, runtime.DevcontainerName, recreate); err != nil {
		// A refused --recreate keeps its own envelope (conflict, exit 4).
		var oe *output.Error
		if recreate && errors.As(err, &oe) && oe.Code == output.CodeConflict {
			return err
		}
		return fmt.Errorf(
			"pod %q started but its supervisor did not come up: %w "+
				"(retry with `pod supervisor up %s`)", pod.Name, err, pod.Name)
	}
	return nil
}

// supervisorBeforeStop brings the supervisor down ahead of the
// adapter stop, while the pod host is still reachable. A failure is
// reported and never blocks the stop: the pod stopping ends the
// sandbox either way, and the service removes the registry entry first.
func (a *App) supervisorBeforeStop(cmd *cobra.Command, pod *domain.Pod) {
	if !supervisorOn(pod) {
		return
	}
	a.supervisorRelease(cmd, pod, "supervisor down")
}

// supervisorBeforeDestroy releases the supervisor-side local state
// (bridge helper, registry entry, token files) and the sandbox. When
// the pod host cannot be reached it still clears the local state, so
// no registry entry outlives the pod. Volumes are not touched.
func (a *App) supervisorBeforeDestroy(cmd *cobra.Command, pod *domain.Pod) {
	if !supervisorOn(pod) {
		return
	}
	a.supervisorRelease(cmd, pod, "supervisor teardown")
}

func (a *App) supervisorRelease(cmd *cobra.Command, pod *domain.Pod, what string) {
	ctx := cmd.Context()
	rt, conn, spec, err := a.sandboxHost(ctx, pod.Name, runtime.DevcontainerName)
	if err != nil {
		cmd.PrintErrf("warning: %s: pod host unreachable (%v); "+
			"clearing local state only\n", what, err)
		conn = nil
		var gerr error
		if rt, gerr = runtime.Default().Get(runtime.DevcontainerName); gerr != nil {
			cmd.PrintErrf("warning: %s: %v\n", what, gerr)
			return
		}
		spec = runtime.SupervisorSpec{Pod: pod.Name}
	}
	if err := a.supervisorOps(cmd).Stop(ctx, rt, conn, spec); err != nil {
		cmd.PrintErrf("warning: %s: %v\n", what, err)
	}
}

// supervisorEffect is the dry-run line for the opt-in hooks.
func supervisorEffect(pod *domain.Pod, up, recreate bool) []cli.Effect {
	if !supervisorOn(pod) {
		return nil
	}
	if up {
		var effs []cli.Effect
		if recreate {
			name := runtime.SupervisorSpec{Pod: pod.Name}.Name()
			effs = append(effs, cli.Effect{
				Kind: "delete", Target: "container:" + name, Reversible: true,
				Detail: "remove the stopped supervisor container so it is created " +
					"again on the configured image (refused while it runs; image " +
					"ids not resolved in a dry run); " + volumesKept,
			})
		}
		return append(effs, cli.Effect{
			Kind: "update", Target: "supervisor:" + pod.Name, Reversible: true,
			Detail: "bring the session supervisor up after the pod starts",
		})
	}
	return []cli.Effect{{
		Kind: "update", Target: "supervisor:" + pod.Name, Reversible: false,
		Detail: "bring the session supervisor down; ends live sessions",
	}}
}

// supervisorBriefFor reports the supervisor block `pod show` adds; nil
// when the pod did not opt in. An unreachable pod host is reported in
// the block, never as a failure of show.
func (a *App) supervisorBriefFor(cmd *cobra.Command, pod *domain.Pod) *supervisorBrief {
	if !supervisorOn(pod) {
		return nil
	}
	b := &supervisorBrief{Enabled: true}
	rt, conn, spec, err := a.sandboxHost(cmd.Context(), pod.Name, runtime.DevcontainerName)
	if err != nil {
		b.Error = err.Error()
		return b
	}
	st, err := a.supervisorOps(cmd).Status(cmd.Context(), rt, conn, spec)
	if err != nil {
		b.Error = err.Error()
		return b
	}
	b.Running, b.Outdated = st.Running, st.Outdated
	return b
}

func supervisorDestroyEffect(pod *domain.Pod) []cli.Effect {
	if !supervisorOn(pod) {
		return nil
	}
	return []cli.Effect{{
		Kind: "delete", Target: "supervisor:" + pod.Name, Reversible: false,
		Detail: "stop the supervisor; remove its bridge helper, registry " +
			"entry and token files",
	}}
}

// supervisorLine is the one-line table form of the show block.
func supervisorLine(b *supervisorBrief) string {
	if b.Error != "" {
		return "enabled, state unknown (" + b.Error + ")"
	}
	state := "stopped"
	if b.Running {
		state = "running"
	}
	return "enabled, " + state + ", outdated: " + outdatedStr(b.Outdated)
}
