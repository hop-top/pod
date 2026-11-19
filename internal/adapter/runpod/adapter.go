package runpod

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

const (
	// defaultBootTimeout bounds how long Create and Start wait
	// for a pod to reach RUNNING. Generous: PROVISIONING covers
	// the image pull, and multi-GB CUDA images take minutes.
	defaultBootTimeout = 10 * time.Minute

	// pollInterval spaces the GetPod status polls. v2 has no
	// wait_for_status long-poll, so readiness is plain polling.
	pollInterval = 3 * time.Second

	// cleanupTimeout bounds the detached-context terminate that
	// keeps a failed Create from leaving a billed orphan.
	cleanupTimeout = 30 * time.Second

	// defaultVolumePath is where Runpod mounts pod volumes by
	// convention; stop/start preserves data under it.
	defaultVolumePath = "/workspace"
)

// Option configures an Adapter.
type Option func(*Adapter)

// WithBootTimeout bounds how long Create/Start wait for the pod
// to reach RUNNING.
func WithBootTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.bootTimeout = d }
}

// WithSSHKeyPath sets the default private key whose .pub sibling
// is injected into created pods (default: ~/.ssh/id_ed25519, the
// key Runpod's own SSH docs walk users through generating).
func WithSSHKeyPath(p string) Option {
	return func(a *Adapter) { a.sshKeyPath = p }
}

// Adapter implements poddomain.Adapter on Runpod pods.
type Adapter struct {
	client      RunpodClient
	bootTimeout time.Duration
	sshKeyPath  string

	// pollEvery spaces status polls; zero means pollInterval.
	// Unexported: only tests shrink it.
	pollEvery time.Duration
}

// New creates a Runpod adapter backed by the given client.
func New(
	client RunpodClient, opts ...Option,
) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"runpod: client must not be nil",
		)
	}
	a := &Adapter{
		client:      client,
		bootTimeout: defaultBootTimeout,
	}
	for _, o := range opts {
		if o != nil {
			o(a)
		}
	}
	return a, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderRunpod
}

// defaultSSHKeyPath is the key Runpod's SSH documentation has
// users generate and register; its .pub sibling is what gets
// injected into pods.
func defaultSSHKeyPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf(
			"runpod: resolve home dir: %w", err,
		)
	}
	return filepath.Join(home, ".ssh", "id_ed25519"), nil
}

// resolveSSHKey picks the private key for this pod: the
// runpod.ssh_key override, the WithSSHKeyPath option, or the
// documented default. It returns the private key path plus the
// public key material read from its .pub sibling. An explicitly
// overridden key must exist; the implicit default is allowed to
// be absent (pubkey empty), in which case SSH falls back to the
// account's registered keys via startSsh.
func (a *Adapter) resolveSSHKey(
	overrides map[string]any,
) (keyPath, pubKey string, err error) {
	explicit := false
	keyPath = a.sshKeyPath
	if v, ok := overrides["runpod.ssh_key"].(string); ok {
		keyPath = v
		explicit = true
	}
	if keyPath == "" {
		keyPath, err = defaultSSHKeyPath()
		if err != nil {
			return "", "", err
		}
	}
	raw, readErr := os.ReadFile(keyPath + ".pub")
	if readErr != nil {
		if explicit {
			return "", "", fmt.Errorf(
				"runpod: runpod.ssh_key: read public key: %w",
				readErr,
			)
		}
		// Default key absent: no injection; startSsh still
		// applies the account's registered keys, if any.
		return keyPath, "", nil
	}
	return keyPath, strings.TrimSpace(string(raw)), nil
}

// buildCreateParams maps a PodSpec (plus runpod.* overrides)
// onto the v2 create body. The API demands exactly one of
// gpu/cpu, an image (or template), and a name; each requirement
// is enforced here with the fix named, because a created GPU pod
// bills real money the moment it lands.
func buildCreateParams(
	spec poddomain.PodSpec, pubKey string,
) (CreateParams, error) {
	if err := ValidateOverrides(spec.Overrides); err != nil {
		return CreateParams{}, err
	}

	cpuFlavor, _ :=
		spec.Overrides["runpod.cpu_flavor"].(string)
	if cpuFlavor != "" && spec.GPUs.Type != "" {
		return CreateParams{}, fmt.Errorf(
			"runpod: spec requests GPU type %q and override "+
				"runpod.cpu_flavor %q; a pod is GPU or CPU, "+
				"not both", spec.GPUs.Type, cpuFlavor,
		)
	}
	if cpuFlavor == "" && spec.GPUs.Type == "" {
		return CreateParams{}, fmt.Errorf(
			"runpod: pod needs a compute request: set a GPU " +
				"type (e.g. --gpu \"NVIDIA GeForce RTX 4090\"; " +
				"see GET /v2/catalog/gpus) or the " +
				"runpod.cpu_flavor override for a CPU pod",
		)
	}

	templateID, _ :=
		spec.Overrides["runpod.template"].(string)
	if spec.Image == "" && templateID == "" {
		return CreateParams{}, fmt.Errorf(
			"runpod: pod needs an image (e.g. " +
				"runpod/pytorch, see Runpod's template " +
				"gallery) or the runpod.template override",
		)
	}

	params := CreateParams{
		Name:            spec.Name,
		Image:           spec.Image,
		TemplateID:      templateID,
		ContainerDiskGB: spec.Disk,
		StartSSH:        true,
	}
	if params.Name == "" {
		// The v2 API requires a name; it need not be unique.
		params.Name = "pod"
	}

	if cpuFlavor != "" {
		params.CPUFlavorID = cpuFlavor
		params.VCPUCount = spec.CPU
		if params.VCPUCount == 0 {
			params.VCPUCount = 2
		}
		if params.VCPUCount&(params.VCPUCount-1) != 0 {
			return CreateParams{}, fmt.Errorf(
				"runpod: CPU pods take a power-of-two vCPU "+
					"count, got %d", params.VCPUCount,
			)
		}
	} else {
		params.GPUTypeID = spec.GPUs.Type
		params.GPUCount = spec.GPUs.Count
		if params.GPUCount == 0 {
			params.GPUCount = 1
		}
	}

	if v, ok := spec.Overrides["runpod.cloud"].(string); ok {
		params.CloudType = strings.ToUpper(v)
	}
	if v, ok :=
		spec.Overrides["runpod.data_center"].(string); ok {
		params.DataCenterID = v
	}
	if gb, ok := overrideInt(
		spec.Overrides, "runpod.volume_gb",
	); ok {
		params.VolumeGB = gb
		params.VolumePath = defaultVolumePath
	}

	// 22/tcp is what makes the direct (full feature) SSH
	// endpoint possible; extra ports ride the override.
	ports := []string{"22/tcp"}
	if v, ok := spec.Overrides["runpod.ports"].(string); ok {
		for _, p := range strings.Split(v, ",") {
			p = strings.TrimSpace(p)
			if p != "" && p != "22/tcp" {
				ports = append(ports, p)
			}
		}
	}
	params.Ports = ports

	env := make(map[string]string, len(spec.EnvVars)+2)
	for k, v := range spec.EnvVars {
		env[k] = v
	}
	if pubKey != "" {
		// PUBLIC_KEY is the authorized_keys convention Runpod's
		// official images boot sshd from; SSH_PUBLIC_KEY is the
		// documented per-pod override for proxy-side auth. Both
		// carry the same key so proxy and direct agree. A key
		// the user set explicitly wins.
		if _, ok := env["PUBLIC_KEY"]; !ok {
			env["PUBLIC_KEY"] = pubKey
		}
		if _, ok := env["SSH_PUBLIC_KEY"]; !ok {
			env["SSH_PUBLIC_KEY"] = pubKey
		}
	}
	params.Env = env

	return params, nil
}

// overrideInt reads an integer override that may arrive as int
// (CLI) or float64 (JSON/YAML decoding).
func overrideInt(
	overrides map[string]any, key string,
) (int, bool) {
	switch v := overrides[key].(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	keyPath, pubKey, err := a.resolveSSHKey(spec.Overrides)
	if err != nil {
		return nil, nil, err
	}
	params, err := buildCreateParams(spec, pubKey)
	if err != nil {
		return nil, nil, err
	}
	bootTimeout := a.bootTimeout
	if v, ok :=
		spec.Overrides["runpod.boot_timeout"].(string); ok {
		// Validated by ValidateOverrides above.
		bootTimeout, _ = time.ParseDuration(v)
	}

	created, err := a.client.CreatePod(ctx, params)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"runpod: create pod: %w", err,
		)
	}

	final, err := a.awaitRunning(ctx, created.ID, bootTimeout)
	if err != nil {
		// The pod exists but never became usable; terminate it
		// so a failed Create does not leave a billed orphan.
		// Detached context: ctx may already be the reason the
		// wait failed.
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(), cleanupTimeout,
		)
		defer cancel()
		_ = a.client.TerminatePod(cleanupCtx, created.ID)
		return nil, nil, err
	}

	podName := spec.Name
	if podName == "" {
		podName = created.ID
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        created.ID,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  podMetadata(final),
	}
	return pod, a.connector(final, keyPath), nil
}

// podMetadata records the placement and billing facts worth
// surfacing next to the pod.
func podMetadata(p *Pod) map[string]string {
	meta := map[string]string{"pod": p.ID}
	if p.Cloud != "" {
		meta["cloud"] = p.Cloud
	}
	if p.DataCenterID != "" {
		meta["data_center"] = p.DataCenterID
	}
	if p.CostPerHr > 0 {
		meta["cost_per_hr"] = fmt.Sprintf(
			"%.4f", p.CostPerHr,
		)
	}
	if p.GPU != nil {
		meta["gpu"] = fmt.Sprintf(
			"%dx %s", p.GPU.Count, p.GPU.ID,
		)
	}
	if p.CPU != nil {
		meta["cpu_flavor"] = p.CPU.ID
	}
	return meta
}

// Destroy terminates the pod. A 404 means it is already gone,
// which is the outcome Destroy exists to guarantee — treated as
// success.
func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	err := a.client.TerminatePod(ctx, id)
	var apiErr *APIError
	if errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusNotFound {
		return a.forgetHostKeys(id, "already gone")
	}
	if err != nil {
		return fmt.Errorf(
			"runpod: terminate pod: %w", err,
		)
	}
	return a.forgetHostKeys(id, "destroyed")
}

// forgetHostKeys drops the pod's pinned host keys after the
// provider call succeeded. A recycled id then starts clean, and a
// resumed pod (Stop wipes the container disk, sshd key included)
// is trusted afresh on first contact.
func (a *Adapter) forgetHostKeys(id, what string) error {
	if err := sshconn.ForgetHostKeys("runpod", id); err != nil {
		return fmt.Errorf(
			"runpod: pod %s %s, but clearing pinned host "+
				"keys failed: %w", id, what, err,
		)
	}
	return nil
}

// Stop releases the pod's GPU/CPU compute while keeping its
// volume disk; the pod moves to EXITED and its hourly cost drops
// to storage-only (volume disk bills at the stopped rate;
// Runpod's pricing page has the numbers). Two documented
// caveats, worth repeating wherever Stop is described: the
// container disk is WIPED on stop — only data under /workspace
// (the volume mount) survives — and the resumed pod may come
// back with zero GPUs if the host's GPUs were rented out in the
// meantime (Start surfaces that).
//
// A 409 means the action is invalid for the pod's current
// status; when that status turns out to be EXITED already, the
// outcome Stop promises holds, so it is success.
func (a *Adapter) Stop(
	ctx context.Context, id string,
) error {
	_, err := a.client.PodAction(ctx, id, ActionStop)
	var apiErr *APIError
	if errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusConflict {
		pod, getErr := a.client.GetPod(ctx, id)
		if getErr == nil && pod.Status == StatusExited {
			return a.forgetHostKeys(id, "stopped")
		}
	}
	if err != nil {
		return fmt.Errorf("runpod: stop pod: %w", err)
	}
	return a.forgetHostKeys(id, "stopped")
}

// Start resumes a stopped pod and waits for it to reach RUNNING.
// Runpod resumes onto the same host machine (that is what
// preserves the volume disk), which means the GPUs the pod had
// may have been rented to someone else while it was stopped: the
// pod then starts with ZERO GPUs attached — documented behavior,
// not an error the API raises. A GPU pod that resumed compute-
// less is still running and billed, so Start refuses to call
// that success and says exactly what to do instead.
func (a *Adapter) Start(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	_, err := a.client.PodAction(ctx, id, ActionStart)
	var apiErr *APIError
	if errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusConflict {
		// Invalid for current status — already running is the
		// benign case; anything else is real.
		pod, getErr := a.client.GetPod(ctx, id)
		if getErr == nil && pod.Status == StatusRunning {
			err = nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf(
			"runpod: start pod: %w", err,
		)
	}

	final, err := a.awaitRunning(ctx, id, a.bootTimeout)
	if err != nil {
		return nil, err
	}
	if final.GPU != nil && final.GPU.Count == 0 {
		return nil, fmt.Errorf(
			"runpod: pod %s resumed with zero GPUs — its "+
				"host's GPUs were rented out while it was "+
				"stopped. The pod IS running and billing at "+
				"the compute-less rate: ssh in to fetch data, "+
				"then stop it and retry later, or terminate "+
				"it", id,
		)
	}
	return a.connectorFromKey(final), nil
}

func (a *Adapter) Connect(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	pod, err := a.client.GetPod(ctx, id)
	if err != nil {
		return nil, fmt.Errorf(
			"runpod: get pod: %w", err,
		)
	}
	return a.connectorFromKey(pod), nil
}

// connectorFromKey builds the transport using the adapter's
// ambient key resolution (option or documented default). The
// per-pod runpod.ssh_key override is honored on the verbs that
// carry overrides via context.
func (a *Adapter) connectorFromKey(
	pod *Pod,
) *runpodConnector {
	keyPath := a.sshKeyPath
	if keyPath == "" {
		if p, err := defaultSSHKeyPath(); err == nil {
			keyPath = p
		}
	}
	return a.connector(pod, keyPath)
}

func (a *Adapter) connector(
	pod *Pod, keyPath string,
) *runpodConnector {
	conn := &runpodConnector{
		podID:   pod.ID,
		keyPath: keyPath,
	}
	if pod.SSH != nil {
		conn.direct = pod.SSH.Direct
		conn.proxy = pod.SSH.Proxy
	}
	return conn
}

// awaitRunning polls GetPod until the pod reaches RUNNING, a
// terminal/failed state, or the timeout elapses. Every failure
// names the step and the last observed status.
func (a *Adapter) awaitRunning(
	ctx context.Context, id string, timeout time.Duration,
) (*Pod, error) {
	deadline := time.Now().Add(timeout)
	for {
		pod, err := a.client.GetPod(ctx, id)
		if err != nil {
			return nil, fmt.Errorf(
				"runpod: wait for pod %s: %w", id, err,
			)
		}
		switch pod.Status {
		case StatusRunning:
			return pod, nil
		case StatusError:
			return nil, fmt.Errorf(
				"runpod: pod %s entered ERROR while booting",
				id,
			)
		case StatusTerminated:
			return nil, fmt.Errorf(
				"runpod: pod %s was terminated while booting",
				id,
			)
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf(
				"runpod: pod %s still %s after %s",
				id, pod.Status, timeout,
			)
		}
		wait := a.pollEvery
		if wait == 0 {
			wait = pollInterval
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf(
				"runpod: wait for pod %s: %w",
				id, ctx.Err(),
			)
		case <-time.After(wait):
		}
	}
}
