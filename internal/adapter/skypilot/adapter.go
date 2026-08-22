package skypilot

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"

	"hop.top/kit/go/runtime/domain"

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

// Adapter implements poddomain.Adapter by shelling out to the
// sky CLI binary.
type Adapter struct {
	sm  *domain.StateMachine
	run runner
}

// New creates a SkyPilot adapter. sm may be nil (no transition
// validation).
func New(sm *domain.StateMachine, opts ...Option) *Adapter {
	a := &Adapter{sm: sm, run: &execRunner{}}
	for _, o := range opts {
		// A nil Option is skipped rather than called: cmd/pod's
		// discovery passes New(nil) at some call sites, and nil
		// binds as a single nil Option, not an empty slice.
		if o == nil {
			continue
		}
		o(a)
	}
	return a
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderSkyPilot
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	args := []string{"launch", "--yes"}

	if spec.Name != "" {
		args = append(args, "--cluster", spec.Name)
	}
	if cloud := providerCloud(spec); cloud != "" {
		// sky 0.13.0 deprecated --cloud/--region/--zone in favor
		// of --infra (which also accepts cloud/region forms).
		args = append(args, "--infra", cloud)
	}
	if spec.GPUs.Type != "" {
		gpu := spec.GPUs.Type
		if spec.GPUs.Count > 0 {
			gpu = fmt.Sprintf("%s:%d", gpu, spec.GPUs.Count)
		}
		args = append(args, "--gpus", gpu)
	}
	if spec.Image != "" {
		args = append(args, "--image-id", spec.Image)
	}

	if spec.CPU > 0 {
		args = append(args, "--cpus", fmt.Sprintf("%d", spec.CPU))
	}
	if spec.RAM > 0 {
		args = append(args, "--memory", fmt.Sprintf("%d", spec.RAM))
	}
	if spec.Disk > 0 {
		// sky 0.13.0 has no --disk; the flag is --disk-size
		// ("No such option: --disk", measured live).
		args = append(args, "--disk-size", fmt.Sprintf("%d", spec.Disk))
	}

	for k, v := range spec.EnvVars {
		args = append(args, "--env", k+"="+v)
	}

	stdout, stderr, err := a.run.Run(ctx, "sky", args...)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"sky launch: %w\nstderr: %s", err, stderr,
		)
	}

	cluster := parseClusterName(stdout, spec.Name)
	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        cluster,
		Name:      cluster,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  map[string]string{"cluster": cluster},
	}

	conn := &skyConnector{cluster: cluster, run: a.run}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	opts poddomain.DestroyOpts,
) error {
	if a.sm != nil {
		from := poddomain.StatusToState(poddomain.StatusRunning)
		to := poddomain.StateDestroyed
		if err := a.sm.Transition(ctx, from, to, false); err != nil {
			return err
		}
	}

	if opts.KeepStorage {
		log.Printf(
			"skypilot: KeepStorage ignored; " +
				"SkyPilot does not support selective storage",
		)
	}

	_, stderr, err := a.run.Run(
		ctx, "sky", "down", id, "--yes",
	)
	if err != nil {
		return fmt.Errorf(
			"sky down: %w\nstderr: %s", err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Start(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	if a.sm != nil {
		from := poddomain.StatusToState(poddomain.StatusStopped)
		to := poddomain.StateRunning
		if err := a.sm.Transition(ctx, from, to, false); err != nil {
			return nil, err
		}
	}

	_, stderr, err := a.run.Run(ctx, "sky", "start", id)
	if err != nil {
		return nil, fmt.Errorf(
			"sky start: %w\nstderr: %s", err, stderr,
		)
	}
	return &skyConnector{cluster: id, run: a.run}, nil
}

func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	if a.sm != nil {
		from := poddomain.StatusToState(poddomain.StatusRunning)
		to := poddomain.StateStopped
		if err := a.sm.Transition(ctx, from, to, false); err != nil {
			return err
		}
	}

	_, stderr, err := a.run.Run(ctx, "sky", "stop", id)
	if err != nil {
		return fmt.Errorf(
			"sky stop: %w\nstderr: %s", err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &skyConnector{cluster: id, run: a.run}, nil
}

// providerCloud maps PodSpec overrides to a sky --infra value.
func providerCloud(spec poddomain.PodSpec) string {
	if v, ok := spec.Overrides["cloud"]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// parseClusterName extracts the cluster name from sky launch
// output. Falls back to the user-supplied name or "sky-cluster".
func parseClusterName(stdout, fallback string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if strings.Contains(line, "Cluster") &&
			strings.Contains(line, "launched") {
			parts := strings.Fields(line)
			for i, p := range parts {
				if p == "Cluster" && i+1 < len(parts) {
					return parts[i+1]
				}
			}
		}
	}
	if fallback != "" {
		return fallback
	}
	return "sky-cluster"
}
