package cli

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
)

// SecretHost resolves where a pod's supervisor sandbox lives: the
// runtime, the pod-host connector and the supervisor spec. `pod
// secret`, `pod supervisor` and the opt-in lifecycle hooks share it.
// Tests replace it.
type SecretHost func(
	ctx context.Context, pod, runtimeName string,
) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error)

// secretRow is one declared secret. Names, sources and the sandbox
// path only: never a value.
type secretRow struct {
	Pod     string `table:"POD"     json:"pod"     yaml:"pod"`
	Harness string `table:"HARNESS" json:"harness" yaml:"harness"`
	Env     string `table:"ENV"     json:"env"     yaml:"env"`
	Source  string `table:"SOURCE"  json:"source"  yaml:"source"`
	File    string `table:"FILE"    json:"file"    yaml:"file"`
}

// secretSetResult is the structured success document for set.
type secretSetResult struct {
	Pod      string `json:"pod" yaml:"pod"`
	Harness  string `json:"harness" yaml:"harness"`
	Env      string `json:"env" yaml:"env"`
	File     string `json:"file" yaml:"file"`
	Wrote    bool   `json:"wrote" yaml:"wrote"`
	Declared bool   `json:"declared" yaml:"declared"`
}

func (a *App) secretStore() (*runtime.SecretStore, error) {
	if a.Secrets != nil {
		return a.Secrets, nil
	}
	return runtime.DefaultSecretStore()
}

// sandboxHost is the one resolution path to a pod's supervisor
// sandbox: the named runtime plus the pod-host connector.
func (a *App) sandboxHost(
	ctx context.Context, pod, rtName string,
) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error) {
	if a.SecretHost != nil {
		return a.SecretHost(ctx, pod, rtName)
	}
	rt, err := runtime.Default().Get(rtName)
	if err != nil {
		return nil, nil, runtime.SupervisorSpec{}, usageErr(err.Error(),
			"use --runtime devcontainer")
	}
	rc, err := resolveConnector(ctx, a.Comp, pod)
	if err != nil {
		return nil, nil, runtime.SupervisorSpec{}, err
	}
	return rt, rc.Conn, runtime.SupervisorSpec{Pod: rc.Pod.Name}, nil
}

func usageErr(msg, fix string) error {
	return &output.Error{
		Code: output.CodeUsage, Message: msg, SuggestedFix: fix, ExitCode: 2,
	}
}

// secretErr maps a runtime refusal onto a usage envelope (exit 2) so a
// refused name or source is never mistaken for a transient failure.
func secretErr(err error) error {
	var rl *runtime.RefusedRotatingLogin
	if errors.As(err, &rl) {
		return usageErr(err.Error(),
			"log in inside the sandbox, or store a long-lived token in aps "+
				"and use --from-aps <profile>/<KEY>")
	}
	var oe *output.Error
	if errors.As(err, &oe) {
		return err
	}
	return err
}

func (a *App) newSecretCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secret",
		Short: "Manage a pod's declared harness secrets",
		Long: `Secret manages the static credentials a harness reads from
its environment (an API key, a long-lived token) inside a pod's
supervisor sandbox.

  pod secret set <pod> <harness> <ENV>   provision a secret
  pod secret list [pod]                  declared secrets (names only)
  pod secret rm <pod> <harness> <ENV>    remove a secret

Each secret is written into the sandbox as its own 0600 file owned
by the supervisor user, under the supervisor state directory the
harness account cannot read. The value is streamed over stdin: it is
never in argv, a log, a config file or a file on the pod host. A
session spec names only the file path.

Only a pod-declared env name for the harness is accepted (claude:
CLAUDE_CODE_OAUTH_TOKEN, ANTHROPIC_API_KEY; codex: OPENAI_API_KEY;
opencode and pi: provider API keys). Anything else is refused.

pod never copies a rotating login (~/.claude, ~/.codex/auth.json,
pi or opencode auth files, the macOS Keychain) into a sandbox: a
refresh on either side invalidates the other copy. Log in inside the
sandbox; for unattended use store a long-lived token from
claude setup-token in aps.`,
	}
	cmd.AddCommand(a.newSecretSetCmd(), a.newSecretListCmd(), a.newSecretRmCmd())
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func addSecretRuntimeFlag(cmd *cobra.Command) {
	cmd.Flags().String("runtime", runtime.DevcontainerName,
		"sandbox runtime holding the secret (devcontainer)")
}

func (a *App) newSecretSetCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "set <pod> <harness> <ENV>",
		Short: "Provision a declared harness secret into a pod's sandbox",
		Long: `Set provisions one declared secret and records its declaration
(source reference, never the value).

Exactly one source:

  --from-aps <profile>/<KEY>   a secret in an aps profile, read through
                               aps run (no value in argv or output)
  --from-file <path>           a local file: regular, not a symlink,
                               owned by you, mode 0600, one line,
                               8 B to 8 KiB

An existing sandbox secret is kept; --rotate replaces it. The
supervisor sandbox must be running (pod supervisor up, or pod start
on a pod created with --supervisor).

Use --dry-run to print the plan without reading or sending a value.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runSecretSet(cmd, args)
		},
	}
	cmd.Flags().String("from-aps", "", "source: aps profile secret <profile>/<KEY>")
	cmd.Flags().String("from-file", "", "source: local 0600 file (absolute path)")
	cmd.Flags().Bool("rotate", false, "replace an existing sandbox secret")
	addSecretRuntimeFlag(cmd)
	addNoteFlag(cmd, &note)
	cli.SetSideEffect(cmd, cli.SideEffectWrite)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) runSecretSet(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	podName, harness, env := args[0], args[1], args[2]
	fromAPS, _ := cmd.Flags().GetString("from-aps")
	fromFile, _ := cmd.Flags().GetString("from-file")
	rotate, _ := cmd.Flags().GetBool("rotate")
	rtName, _ := cmd.Flags().GetString("runtime")
	format := a.Root.Viper.GetString("format")

	if (fromAPS == "") == (fromFile == "") {
		return usageErr("give exactly one of --from-aps and --from-file",
			"e.g. --from-aps ci/CLAUDE_CODE_OAUTH_TOKEN")
	}
	src := runtime.SecretSource{Kind: runtime.SourceAPS, Ref: fromAPS}
	if fromFile != "" {
		src = runtime.SecretSource{Kind: runtime.SourceFile, Ref: fromFile}
	}
	d := runtime.DeclaredSecret{Harness: harness, Env: env, Source: src}
	if err := d.Validate(); err != nil {
		return secretErr(usageErr(err.Error(),
			"run `pod secret --help` for the accepted names and sources"))
	}

	if cli.IsDryRun(cmd) {
		plan := cli.Plan{
			Command: "pod secret set",
			Args: map[string]any{
				"pod": podName, "harness": harness, "env": env,
				"source": src.Kind + ":" + src.Ref, "rotate": rotate,
			},
			Effects: []cli.Effect{
				{Kind: "write", Target: "secret-store:" + podName,
					Reversible: true,
					Detail:     "record the declaration (source reference, no value)"},
				{Kind: "write", Target: "sandbox:" + d.Path(), Reversible: true,
					Detail: "0600 file owned by the supervisor user, streamed over stdin; " +
						"kept if present unless --rotate"},
			},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	store, err := a.secretStore()
	if err != nil {
		return err
	}
	rt, conn, spec, err := a.sandboxHost(ctx, podName, rtName)
	if err != nil {
		return err
	}
	v, err := runtime.ResolveSecret(ctx, src)
	if err != nil {
		return secretErr(err)
	}
	wrote, err := runtime.ProvisionSecret(ctx, rt, conn, spec, harness, env, v, rotate)
	for i := range v {
		v[i] = 0
	}
	if err != nil {
		return secretErr(err)
	}
	if err := store.Put(podName, d); err != nil {
		return err
	}
	return output.Dispatch(cmd, a.Root.Viper, secretSetResult{
		Pod: podName, Harness: harness, Env: env, File: d.Path(),
		Wrote: wrote, Declared: true,
	})
}

func (a *App) newSecretListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list [pod]",
		Short: "List declared harness secrets (names only)",
		Long: `List prints each declared secret: pod, harness, env name,
source reference and the sandbox file path. Never a value. An empty
result renders an empty JSON array under --format json.`,
		Args: cobra.MaximumNArgs(1),
		RunE: a.runSecretList,
	}
	cli.SetSideEffect(cmd, cli.SideEffectRead)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) runSecretList(cmd *cobra.Command, args []string) error {
	store, err := a.secretStore()
	if err != nil {
		return err
	}
	var pods []string
	if len(args) == 1 {
		pods = []string{args[0]}
	} else {
		pods, err = store.Pods()
		if err != nil {
			return err
		}
	}
	rows := []secretRow{}
	for _, p := range pods {
		ds, err := store.Load(p)
		if err != nil {
			return secretErr(err)
		}
		for _, d := range ds {
			rows = append(rows, secretRow{
				Pod: p, Harness: d.Harness, Env: d.Env,
				Source: d.Source.Kind + ":" + d.Source.Ref, File: d.Path(),
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Pod+rows[i].Harness+rows[i].Env <
			rows[j].Pod+rows[j].Harness+rows[j].Env
	})
	return output.Dispatch(cmd, a.Root.Viper, rows)
}

func (a *App) newSecretRmCmd() *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "rm <pod> <harness> <ENV>",
		Short: "Remove a declared harness secret",
		Long: `Rm deletes the secret file in the sandbox and drops the
declaration. Confirmation is gated by the global --confirm flag
(auto|yes|no|prompt): prompts on a TTY, refuses on non-TTY unless
--confirm=yes. Use --dry-run to preview.`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SetContext(withNoteCtx(cmd.Context(), note))
			return a.runSecretRm(cmd, args)
		},
	}
	addSecretRuntimeFlag(cmd)
	addNoteFlag(cmd, &note)
	cli.SetSideEffect(cmd, cli.SideEffectDestructive)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	return cmd
}

func (a *App) runSecretRm(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	podName, harness, env := args[0], args[1], args[2]
	rtName, _ := cmd.Flags().GetString("runtime")
	format := a.Root.Viper.GetString("format")
	if err := runtime.CheckSecretName(harness, env); err != nil {
		return usageErr(err.Error(), "run `pod secret list` for declared secrets")
	}
	path := runtime.SecretPath(harness, env)

	if cli.IsDryRun(cmd) {
		plan := cli.Plan{
			Command: "pod secret rm",
			Args:    map[string]any{"pod": podName, "harness": harness, "env": env},
			Effects: []cli.Effect{
				{Kind: "delete", Target: "sandbox:" + path, Reversible: false,
					Detail: "remove the secret file in the supervisor sandbox"},
				{Kind: "delete", Target: "secret-store:" + podName, Reversible: true,
					Detail: "drop the declaration"},
			},
			GeneratedAt: time.Now().UTC(),
		}
		return output.RenderPlan(cmd.OutOrStdout(), format, plan)
	}

	store, err := a.secretStore()
	if err != nil {
		return err
	}
	rt, conn, spec, err := a.sandboxHost(ctx, podName, rtName)
	if err != nil {
		return err
	}
	if err := runtime.RemoveSecret(ctx, rt, conn, spec, harness, env); err != nil {
		return secretErr(err)
	}
	found, err := store.Remove(podName, harness, env)
	if err != nil {
		return err
	}
	return output.Dispatch(cmd, a.Root.Viper, struct {
		Pod      string `json:"pod" yaml:"pod"`
		Harness  string `json:"harness" yaml:"harness"`
		Env      string `json:"env" yaml:"env"`
		Removed  bool   `json:"removed" yaml:"removed"`
		Declared bool   `json:"was_declared" yaml:"was_declared"`
	}{podName, harness, env, true, found})
}
