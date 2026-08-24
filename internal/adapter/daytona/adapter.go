package daytona

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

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

// Option configures an Adapter.
type Option func(*Adapter)

// WithRunner injects a custom runner (test double).
func WithRunner(r runner) Option {
	return func(a *Adapter) { a.run = r }
}

// Adapter implements poddomain.Adapter by shelling out to
// the daytona CLI binary.
//
// Verb surface targets the sandbox-centric CLI (v0.205.x):
// `create`, `delete`, `start`, `stop`, `exec`. The earlier
// `workspace <verb>` surface this adapter was written against
// no longer exists upstream.
type Adapter struct {
	run runner
}

// New creates a Daytona adapter.
//
// A nil Option is skipped rather than called. cmd/pod passes
// New(nil) when it discovers the binary on PATH, so calling it
// crashed every pod command the moment a daytona binary existed on
// the machine — a panic triggered by an unrelated program being
// installed, before any verb ran.
func New(opts ...Option) *Adapter {
	a := &Adapter{run: &execRunner{}}
	for _, o := range opts {
		if o == nil {
			continue
		}
		o(a)
	}
	return a
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderDaytona
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	// The sandbox CLI selects GPUs by unit count only
	// (`--gpu int`); there is no flag to pick a GPU model, so a
	// requested type cannot be honored. Refusing beats silently
	// provisioning whatever the account's default GPU is.
	if spec.GPUs.Type != "" {
		return nil, nil, fmt.Errorf(
			"daytona: GPU type %q cannot be requested: the "+
				"daytona CLI selects GPUs by count only (--gpu N)",
			spec.GPUs.Type,
		)
	}

	args := []string{"create"}

	if spec.Name != "" {
		args = append(args, "--name", spec.Name)
	}

	if snap, ok :=
		spec.Overrides["daytona.snapshot"].(string); ok &&
		snap != "" {
		args = append(args, "--snapshot", snap)
	}

	if target, ok :=
		spec.Overrides["daytona.target"].(string); ok &&
		target != "" {
		args = append(args, "--target", target)
	}

	if spec.GPUs.Count > 0 {
		args = append(
			args, "--gpu", strconv.Itoa(spec.GPUs.Count),
		)
	}

	for k, v := range spec.EnvVars {
		args = append(args, "--env", k+"="+v)
	}

	stdout, stderr, err := a.run.Run(
		ctx, "daytona", args...,
	)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"daytona create: %w\nstderr: %s",
			err, stderr,
		)
	}

	sandbox := parseSandboxName(stdout)
	if sandbox == "" {
		sandbox = spec.Name
	}
	if sandbox == "" {
		// A sandbox we cannot address cannot be exec'd into or
		// deleted; surface the real output instead of inventing
		// a handle.
		return nil, nil, fmt.Errorf(
			"daytona create: cannot determine sandbox name "+
				"from output:\n%s", stdout,
		)
	}

	podName := sandbox
	if spec.Name != "" {
		podName = spec.Name
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        sandbox,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"sandbox": sandbox},
	}

	conn := &daytonaConnector{
		sandbox: sandbox,
		run:     a.run,
	}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	// `delete` does not prompt and has no --yes flag; passing
	// one is a fatal unknown-flag error on the real CLI.
	_, stderr, err := a.run.Run(
		ctx, "daytona", "delete", id,
	)
	if err != nil {
		return fmt.Errorf(
			"daytona delete: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Start(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	_, stderr, err := a.run.Run(
		ctx, "daytona", "start", id,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"daytona start: %w\nstderr: %s",
			err, stderr,
		)
	}
	return &daytonaConnector{
		sandbox: id, run: a.run,
	}, nil
}

func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	_, stderr, err := a.run.Run(
		ctx, "daytona", "stop", id,
	)
	if err != nil {
		return fmt.Errorf(
			"daytona stop: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &daytonaConnector{
		sandbox: id, run: a.run,
	}, nil
}

// createdSandbox matches the confirmation line `daytona create`
// prints on success. Captured verbatim from CLI v0.205.1:
//
//	Sandbox 'pod-port-probe' created successfully
//
// The name is the addressable handle: every sandbox verb accepts
// `[SANDBOX_ID] | [SANDBOX_NAME]`, and the create output carries
// no other identifier (the UUID only appears inside a proxy URL).
var createdSandbox = regexp.MustCompile(
	`Sandbox '([^']+)' created successfully`,
)

// parseSandboxName extracts the sandbox name from daytona create
// output, or returns "" when the confirmation line is absent.
func parseSandboxName(stdout string) string {
	m := createdSandbox.FindStringSubmatch(stdout)
	if m == nil {
		return ""
	}
	return m[1]
}
