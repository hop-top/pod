// Package openshell adapts pod to the OpenShell CLI for
// policy-enforced agent sandboxes.
package openshell

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// runner abstracts command execution for testability.
type runner interface {
	Run(
		ctx context.Context,
		name string,
		args ...string,
	) (stdout, stderr string, err error)
}

// execRunner shells out via os/exec.
type execRunner struct{}

func (r *execRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// forwardStarter launches the long-lived CLI process backing a
// local port forward. Tests inject a fake to avoid spawning real
// subprocesses.
type forwardStarter func(
	ctx context.Context,
	name string,
	args ...string,
) (io.Closer, error)

// Option configures an Adapter.
type Option func(*Adapter)

// WithRunner injects a custom command runner (test double).
func WithRunner(r runner) Option {
	return func(a *Adapter) {
		if r != nil {
			a.run = r
		}
	}
}

// WithForwardStarter injects a custom forward process starter.
func WithForwardStarter(fn forwardStarter) Option {
	return func(a *Adapter) {
		if fn != nil {
			a.startForward = fn
		}
	}
}

// Adapter implements poddomain.Adapter by shelling out to the
// openshell CLI binary (>= v0.1.10).
type Adapter struct {
	run          runner
	startForward forwardStarter
}

// New creates an OpenShell adapter. Nil options are skipped so
// callers passing New(nil) during PATH discovery never panic.
func New(opts ...Option) *Adapter {
	a := &Adapter{
		run:          &execRunner{},
		startForward: startForwardProcess,
	}
	for _, o := range opts {
		if o == nil {
			continue
		}
		o(a)
	}
	return a
}

// Provider reports ProviderOpenShell.
func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderOpenShell
}

// gatewayFlags extracts top-level gateway flags shared across
// openshell CLI invocations.
func gatewayFlags(overrides map[string]any) []string {
	var flags []string
	if gw := strOverride(overrides, "openshell.gateway"); gw != "" {
		flags = append(flags, "--gateway", gw)
	}
	if ep := strOverride(
		overrides, "openshell.gateway_endpoint",
	); ep != "" {
		flags = append(flags, "--gateway-endpoint", ep)
	}
	return flags
}

func buildCreateArgs(
	spec poddomain.PodSpec,
	policyPath string,
) ([]string, error) {
	args := gatewayFlags(spec.Overrides)
	args = append(
		args,
		"sandbox", "create",
		"--detach", "--no-tty", "--output", "json",
	)

	if spec.Name != "" {
		args = append(args, "--name", spec.Name)
	}

	if tpl := strOverride(
		spec.Overrides, "openshell.template",
	); tpl != "" {
		args = append(args, "--template", tpl)
	} else {
		from := strOverride(spec.Overrides, "openshell.from")
		if from == "" {
			from = spec.Image
		}
		if from != "" {
			args = append(args, "--from", from)
		}
		if spec.CPU > 0 {
			args = append(args, "--cpu", strconv.Itoa(spec.CPU))
		}
		if spec.RAM > 0 {
			args = append(
				args, "--memory", fmt.Sprintf("%dGi", spec.RAM),
			)
		}
		if spec.GPUs.Count > 0 {
			args = append(
				args, "--gpu", strconv.Itoa(spec.GPUs.Count),
			)
		}
		if len(spec.EnvVars) > 0 {
			keys := make([]string, 0, len(spec.EnvVars))
			for k := range spec.EnvVars {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				args = append(args, "--env", k+"="+spec.EnvVars[k])
			}
		}
	}

	if raw, ok := spec.Overrides["openshell.providers"]; ok {
		providers, err := parseProviders(raw)
		if err != nil {
			return nil, err
		}
		if len(providers) > 0 {
			args = append(args, "--no-auto-providers")
			for _, p := range providers {
				args = append(args, "--provider", p)
			}
		}
	}

	if policyPath != "" {
		args = append(args, "--policy", policyPath)
	}

	return args, nil
}

type createOutput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phase string `json:"phase"`
}

// Create provisions an OpenShell sandbox and returns its Pod entity
// and transport connector.
func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	if err := Validate(&spec); err != nil {
		return nil, nil, err
	}

	policyPath, cleanup, err := prepareCedarPolicy(spec.Overrides)
	if err != nil {
		return nil, nil, err
	}
	defer cleanup()

	args, err := buildCreateArgs(spec, policyPath)
	if err != nil {
		return nil, nil, err
	}

	stdout, stderr, err := a.run.Run(ctx, "openshell", args...)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"openshell sandbox create: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}

	var parsed createOutput
	if trimmed := strings.TrimSpace(stdout); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return nil, nil, fmt.Errorf(
				"openshell sandbox create: parse json output: %w",
				err,
			)
		}
	}

	sandboxName := strings.TrimSpace(parsed.Name)
	if sandboxName == "" {
		sandboxName = spec.Name
	}
	if sandboxName == "" {
		return nil, nil, fmt.Errorf(
			"openshell sandbox create: cannot determine sandbox "+
				"name from output:\n%s", stdout,
		)
	}
	if err := sshconn.ValidID(sandboxName); err != nil {
		return nil, nil, fmt.Errorf(
			"openshell sandbox create: %w", err,
		)
	}

	podName := sandboxName
	if spec.Name != "" {
		podName = spec.Name
	}

	meta := map[string]string{"sandbox": sandboxName}
	if parsed.ID != "" {
		meta["sandbox_id"] = parsed.ID
	}
	if parsed.Phase != "" {
		meta["phase"] = parsed.Phase
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        sandboxName,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  meta,
	}

	return pod, a.connector(ctx, sandboxName, spec.Overrides), nil
}

// Start resumes a stopped sandbox and returns a fresh Connector.
func (a *Adapter) Start(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("openshell sandbox start: %w", err)
	}
	overrides := poddomain.OverridesFromContext(ctx)
	args := append(gatewayFlags(overrides), "sandbox", "start", id)
	if _, stderr, err := a.run.Run(ctx, "openshell", args...); err != nil {
		return nil, fmt.Errorf(
			"openshell sandbox start: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}
	return a.connector(ctx, id, overrides), nil
}

// Stop pauses a running sandbox.
func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	if err := sshconn.ValidID(id); err != nil {
		return fmt.Errorf("openshell sandbox stop: %w", err)
	}
	overrides := poddomain.OverridesFromContext(ctx)
	args := append(gatewayFlags(overrides), "sandbox", "stop", id)
	if _, stderr, err := a.run.Run(ctx, "openshell", args...); err != nil {
		return fmt.Errorf(
			"openshell sandbox stop: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}
	return nil
}

// Destroy deletes a sandbox and forgets its pinned SSH host keys
// once deletion succeeds.
func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	if err := sshconn.ValidID(id); err != nil {
		return fmt.Errorf("openshell sandbox delete: %w", err)
	}
	overrides := poddomain.OverridesFromContext(ctx)
	args := append(gatewayFlags(overrides), "sandbox", "delete", id)
	if _, stderr, err := a.run.Run(ctx, "openshell", args...); err != nil {
		return fmt.Errorf(
			"openshell sandbox delete: %w\nstderr: %s",
			err, strings.TrimSpace(stderr),
		)
	}
	if err := sshconn.ForgetHostKeys("openshell", id); err != nil {
		return fmt.Errorf(
			"openshell sandbox delete: sandbox %s deleted, but "+
				"clearing pinned host keys failed: %w", id, err,
		)
	}
	return nil
}

// Connect returns a Connector for an existing sandbox.
func (a *Adapter) Connect(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	if err := sshconn.ValidID(id); err != nil {
		return nil, fmt.Errorf("openshell sandbox connect: %w", err)
	}
	overrides := poddomain.OverridesFromContext(ctx)
	return a.connector(ctx, id, overrides), nil
}

// connector constructs an openshellConnector and resolves its SSH
// config best-effort so Exec, Upload, Download, and Forward still
// work even when `sandbox ssh-config` is unavailable.
func (a *Adapter) connector(
	ctx context.Context,
	sandbox string,
	overrides map[string]any,
) *openshellConnector {
	gwFlags := gatewayFlags(overrides)
	conn := &openshellConnector{
		sandbox:      sandbox,
		gwFlags:      gwFlags,
		run:          a.run,
		startForward: a.startForward,
	}
	if cfg, err := resolveSSHConfig(
		ctx, a.run, sandbox, gwFlags,
	); err == nil {
		conn.ssh = cfg
	}
	return conn
}
