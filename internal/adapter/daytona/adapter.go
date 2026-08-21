package daytona

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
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
	args := []string{"workspace", "create", "--yes"}

	tpl, _ := spec.Overrides["daytona.template"].(string)
	if tpl == "" {
		return nil, nil, fmt.Errorf(
			"daytona: daytona.template is required",
		)
	}
	args = append(args, "--template", tpl)

	if target, ok :=
		spec.Overrides["daytona.target"].(string); ok &&
		target != "" {
		args = append(args, "--target", target)
	}

	if spec.GPUs.Type != "" {
		gpu := spec.GPUs.Type
		if spec.GPUs.Count > 0 {
			gpu = fmt.Sprintf(
				"%s:%d", gpu, spec.GPUs.Count,
			)
		}
		args = append(args, "--gpu", gpu)
	}

	for k, v := range spec.EnvVars {
		args = append(args, "--env", k+"="+v)
	}

	stdout, stderr, err := a.run.Run(
		ctx, "daytona", args...,
	)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"daytona workspace create: %w\nstderr: %s",
			err, stderr,
		)
	}

	wsID := parseWorkspaceID(stdout, spec.Name)
	podName := wsID
	if spec.Name != "" {
		podName = spec.Name
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        wsID,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"workspace": wsID},
	}

	conn := &daytonaConnector{
		workspace: wsID,
		run:       a.run,
	}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	_, stderr, err := a.run.Run(
		ctx, "daytona",
		"workspace", "delete", id, "--yes",
	)
	if err != nil {
		return fmt.Errorf(
			"daytona workspace delete: %w\nstderr: %s",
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
		ctx, "daytona", "workspace", "start", id,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"daytona workspace start: %w\nstderr: %s",
			err, stderr,
		)
	}
	return &daytonaConnector{
		workspace: id, run: a.run,
	}, nil
}

func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	_, stderr, err := a.run.Run(
		ctx, "daytona", "workspace", "stop", id,
	)
	if err != nil {
		return fmt.Errorf(
			"daytona workspace stop: %w\nstderr: %s",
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
		workspace: id, run: a.run,
	}, nil
}

// workspaceInfo is the JSON shape returned by daytona
// workspace info --json.
type workspaceInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// parseWorkspaceID extracts the workspace ID from daytona
// create output. Falls back to the user-supplied name.
func parseWorkspaceID(
	stdout, fallback string,
) string {
	stdout = strings.TrimSpace(stdout)
	if stdout != "" {
		// Try JSON parse first.
		var info workspaceInfo
		if json.Unmarshal(
			[]byte(stdout), &info,
		) == nil && info.ID != "" {
			return info.ID
		}
		// Fallback: first non-empty line.
		for _, line := range strings.Split(
			stdout, "\n",
		) {
			line = strings.TrimSpace(line)
			if line != "" {
				return line
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "daytona-workspace"
}
