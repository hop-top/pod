package docker

import (
	"context"
	"fmt"
	"log"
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
// the docker CLI binary.
type Adapter struct {
	run runner
}

// New creates a Docker adapter.
func New(opts ...Option) *Adapter {
	a := &Adapter{run: &execRunner{}}
	for _, o := range opts {
		o(a)
	}
	return a
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderDocker
}

// Validate checks that docker.image is set and applies
// defaults for docker.gpus and docker.runtime.
func Validate(spec *poddomain.PodSpec) error {
	if spec.Overrides == nil {
		spec.Overrides = make(map[string]any)
	}

	img, _ := spec.Overrides["docker.image"].(string)
	if img == "" {
		return fmt.Errorf(
			"docker: docker.image is required",
		)
	}

	if _, ok := spec.Overrides["docker.gpus"]; !ok {
		spec.Overrides["docker.gpus"] = "all"
	}
	if _, ok := spec.Overrides["docker.runtime"]; !ok {
		spec.Overrides["docker.runtime"] = "nvidia"
	}

	return nil
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	if err := Validate(&spec); err != nil {
		return nil, nil, err
	}

	a.checkGPURuntime(ctx)

	args := buildRunArgs(spec)

	stdout, stderr, err := a.run.Run(
		ctx, "docker", args...,
	)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"docker run: %w\nstderr: %s",
			err, stderr,
		)
	}

	containerID := strings.TrimSpace(stdout)
	if containerID == "" {
		containerID = "docker-container"
	}

	podName := containerID[:12]
	if spec.Name != "" {
		podName = spec.Name
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:     containerID,
		Name:   podName,
		Spec:   spec,
		Status: poddomain.StatusRunning,
		Active: true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata: map[string]string{
			"container": containerID,
		},
	}

	conn := &dockerConnector{
		containerID: containerID,
		run:         a.run,
	}
	return pod, conn, nil
}

func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	_, stderr, err := a.run.Run(
		ctx, "docker", "rm", "-f", id,
	)
	if err != nil {
		return fmt.Errorf(
			"docker rm: %w\nstderr: %s", err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Start(
	ctx context.Context,
	id string,
) (poddomain.Connector, error) {
	_, stderr, err := a.run.Run(
		ctx, "docker", "start", id,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"docker start: %w\nstderr: %s",
			err, stderr,
		)
	}
	return &dockerConnector{
		containerID: id, run: a.run,
	}, nil
}

func (a *Adapter) Stop(
	ctx context.Context,
	id string,
) error {
	_, stderr, err := a.run.Run(
		ctx, "docker", "stop", id,
	)
	if err != nil {
		return fmt.Errorf(
			"docker stop: %w\nstderr: %s",
			err, stderr,
		)
	}
	return nil
}

func (a *Adapter) Connect(
	_ context.Context,
	id string,
) (poddomain.Connector, error) {
	return &dockerConnector{
		containerID: id, run: a.run,
	}, nil
}

// buildRunArgs constructs the docker run argument list from
// a validated PodSpec.
func buildRunArgs(spec poddomain.PodSpec) []string {
	args := []string{"run", "-d"}

	gpus, _ := spec.Overrides["docker.gpus"].(string)
	if gpus != "" {
		args = append(args, "--gpus", gpus)
	}

	runtime, _ := spec.Overrides["docker.runtime"].(string)
	if runtime != "" {
		args = append(args, "--runtime", runtime)
	}

	if name, ok :=
		spec.Overrides["docker.name"].(string); ok &&
		name != "" {
		args = append(args, "--name", name)
	} else if spec.Name != "" {
		args = append(args, "--name", spec.Name)
	}

	if vols, ok :=
		spec.Overrides["docker.volumes"].([]string); ok {
		for _, v := range vols {
			args = append(args, "-v", v)
		}
	}

	if ports, ok :=
		spec.Overrides["docker.ports"].([]string); ok {
		for _, p := range ports {
			args = append(args, "-p", p)
		}
	}

	if envs, ok :=
		spec.Overrides["docker.env"].([]string); ok {
		for _, e := range envs {
			args = append(args, "-e", e)
		}
	}

	for k, v := range spec.EnvVars {
		args = append(args, "-e", k+"="+v)
	}

	img, _ := spec.Overrides["docker.image"].(string)
	args = append(args, img)

	return args
}

// checkGPURuntime logs a warning if nvidia runtime is not
// detected in docker info output.
func (a *Adapter) checkGPURuntime(ctx context.Context) {
	stdout, _, err := a.run.Run(
		ctx, "docker", "info",
		"--format", "{{.Runtimes}}",
	)
	if err != nil {
		log.Printf(
			"docker: could not check runtimes: %v", err,
		)
		return
	}
	if !strings.Contains(stdout, "nvidia") {
		log.Printf(
			"docker: nvidia runtime not detected; " +
				"GPU support may not work",
		)
	}
}
