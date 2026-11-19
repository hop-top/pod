package runloop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

const (
	// defaultBootTimeout bounds how long Create and Start wait
	// for a devbox to reach running before giving up.
	defaultBootTimeout = 5 * time.Minute

	// waitSliceSeconds is the per-call wait_for_status budget;
	// the API caps one long-poll at 30 seconds.
	waitSliceSeconds = 30

	// maxKeepAlive is Runloop's documented ceiling for
	// keep_alive_time_seconds: 48 hours.
	maxKeepAlive = 48 * time.Hour

	// defaultExecTimeout bounds one Exec end to end. Generous —
	// builds and installs are legitimate Exec work — but finite,
	// because a command that leaves background children never
	// reaches "completed" (measured live).
	defaultExecTimeout = 15 * time.Minute
)

// Option configures an Adapter.
type Option func(*Adapter)

// WithKeepAlive sets the default devbox lifetime
// (keep_alive_time_seconds). Runloop's server-side default is 1
// hour; the documented maximum is 48 hours. Per-pod overrides via
// the "runloop.keep_alive" spec override win over this default,
// and the KeepAlive API call refreshes the window on a live
// devbox.
func WithKeepAlive(d time.Duration) Option {
	return func(a *Adapter) { a.keepAlive = d }
}

// WithBootTimeout bounds how long Create/Start wait for the
// devbox to reach running.
func WithBootTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.bootTimeout = d }
}

// WithSSHKeyDir overrides where materialized SSH keys and config
// snippets are written (default: ~/.runloop/ssh_keys, shared with
// Runloop's CLI).
func WithSSHKeyDir(dir string) Option {
	return func(a *Adapter) { a.sshKeyDir = dir }
}

// WithExecTimeout bounds how long one Exec waits for its command
// to complete. Daemon-starting commands never complete on
// Runloop; this is the backstop that surfaces them as errors
// instead of hangs.
func WithExecTimeout(d time.Duration) Option {
	return func(a *Adapter) { a.execTimeout = d }
}

// Adapter implements poddomain.Adapter on Runloop devboxes.
type Adapter struct {
	client      RunloopClient
	keepAlive   time.Duration
	bootTimeout time.Duration
	execTimeout time.Duration
	sshKeyDir   string
}

// New creates a Runloop adapter backed by the given client.
func New(
	client RunloopClient, opts ...Option,
) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"runloop: client must not be nil",
		)
	}
	a := &Adapter{
		client:      client,
		bootTimeout: defaultBootTimeout,
		execTimeout: defaultExecTimeout,
	}
	for _, o := range opts {
		if o != nil {
			o(a)
		}
	}
	return a, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderRunloop
}

func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	keepAlive := a.keepAlive
	if v, ok :=
		spec.Overrides["runloop.keep_alive"].(string); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, nil, fmt.Errorf(
				"runloop: invalid runloop.keep_alive: %w",
				err,
			)
		}
		if d <= 0 || d > maxKeepAlive {
			return nil, nil, fmt.Errorf(
				"runloop: runloop.keep_alive %s out of "+
					"range (0 < d <= 48h)", d,
			)
		}
		keepAlive = d
	}
	// Zero means "not set": the field is omitted and Runloop's
	// server-side 1h default applies.
	if keepAlive < 0 || keepAlive > maxKeepAlive {
		return nil, nil, fmt.Errorf(
			"runloop: keep_alive %s out of range "+
				"(0 <= d <= 48h)", keepAlive,
		)
	}

	blueprint := ""
	if v, ok :=
		spec.Overrides["runloop.blueprint"].(string); ok {
		blueprint = v
	}

	size := ""
	if v, ok :=
		spec.Overrides["runloop.resource_size"].(string); ok {
		if !validResourceSizes[v] {
			return nil, nil, fmt.Errorf(
				"runloop: invalid runloop.resource_size: %q",
				v,
			)
		}
		size = v
	}

	dbx, err := a.client.CreateDevbox(ctx, CreateParams{
		Name:             spec.Name,
		Environment:      spec.EnvVars,
		BlueprintName:    blueprint,
		KeepAliveSeconds: int64(keepAlive / time.Second),
		ResourceSize:     size,
	})
	if err != nil {
		return nil, nil, fmt.Errorf(
			"runloop: create devbox: %w", err,
		)
	}

	if err := a.awaitRunning(ctx, dbx.ID); err != nil {
		// The devbox exists but never became usable; shut it
		// down so a failed Create does not leave a billed
		// orphan. Detached context: ctx may already be the
		// reason the wait failed.
		cleanupCtx, cancel := context.WithTimeout(
			context.Background(), 30*time.Second,
		)
		defer cancel()
		_, _ = a.client.ShutdownDevbox(cleanupCtx, dbx.ID)
		return nil, nil, err
	}

	podName := spec.Name
	if podName == "" {
		podName = dbx.ID
	}

	meta := map[string]string{"devbox": dbx.ID}
	if blueprint != "" {
		meta["blueprint"] = blueprint
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        dbx.ID,
		Name:      podName,
		Spec:      spec,
		Status:    poddomain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
		Metadata:  meta,
	}
	return pod, a.connector(ctx, dbx.ID), nil
}

// Destroy shuts the devbox down. A 409 means the devbox already
// reached a terminal state (failed or shut down), which is the
// outcome Destroy exists to guarantee — treated as success.
func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	_ poddomain.DestroyOpts,
) error {
	_, err := a.client.ShutdownDevbox(ctx, id)
	var apiErr *APIError
	if err != nil && !(errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusConflict) {
		return fmt.Errorf(
			"runloop: shutdown devbox: %w", err,
		)
	}
	// Shut down (or already terminal): drop the pinned host keys
	// so a recycled id starts clean.
	if err := sshconn.ForgetHostKeys("runloop", id); err != nil {
		return fmt.Errorf(
			"runloop: devbox %s shut down, but clearing "+
				"pinned host keys failed: %w", id, err,
		)
	}
	return nil
}

// Stop suspends the devbox: the disk is snapshotted and compute
// released. Suspended devboxes stop consuming their keep-alive
// lifetime and resume from the same disk (in-memory state and
// running daemons are lost — this is a disk-only snapshot).
func (a *Adapter) Stop(
	ctx context.Context, id string,
) error {
	if _, err := a.client.SuspendDevbox(
		ctx, id,
	); err != nil {
		return fmt.Errorf(
			"runloop: suspend devbox: %w", err,
		)
	}
	return nil
}

// Start resumes a suspended devbox and waits for it to boot back
// to running.
func (a *Adapter) Start(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	if _, err := a.client.ResumeDevbox(
		ctx, id,
	); err != nil {
		return nil, fmt.Errorf(
			"runloop: resume devbox: %w", err,
		)
	}
	if err := a.awaitRunning(ctx, id); err != nil {
		return nil, err
	}
	return a.connector(ctx, id), nil
}

func (a *Adapter) Connect(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	return a.connector(ctx, id), nil
}

// connector builds the transport for a devbox, materializing SSH
// credentials best-effort: Exec and file transfer ride the HTTP
// API and must not fail because the SSH key fetch did. A nil ssh
// field makes SSHConfig() answer nil, which consumers already
// treat as "not SSH-capable right now".
func (a *Adapter) connector(
	ctx context.Context, id string,
) *runloopConnector {
	conn := &runloopConnector{
		devboxID:    id,
		client:      a.client,
		execTimeout: a.execTimeout,
	}
	keyDir := a.sshKeyDir
	if keyDir == "" {
		dir, err := defaultSSHKeyDir()
		if err != nil {
			return conn
		}
		keyDir = dir
	}
	if ssh, confPath, err := materializeSSH(
		ctx, a.client, id, keyDir,
	); err == nil {
		conn.ssh = ssh
		conn.sshConf = confPath
	}
	return conn
}

// awaitRunning polls wait_for_status in server-bounded slices
// until the devbox reaches running, fails, or the boot timeout
// elapses.
func (a *Adapter) awaitRunning(
	ctx context.Context, id string,
) error {
	deadline := time.Now().Add(a.bootTimeout)
	for {
		dbx, err := a.client.WaitForStatus(
			ctx, id,
			[]string{
				StatusRunning, StatusFailure,
				StatusShutdown,
			},
			waitSliceSeconds,
		)
		switch {
		case errors.Is(err, ErrWaitTimeout):
			if time.Now().After(deadline) {
				return fmt.Errorf(
					"runloop: devbox %s not running "+
						"after %s", id, a.bootTimeout,
				)
			}
			continue
		case err != nil:
			return fmt.Errorf(
				"runloop: wait for devbox %s: %w", id, err,
			)
		}

		switch dbx.Status {
		case StatusRunning:
			return nil
		case StatusFailure:
			return fmt.Errorf(
				"runloop: devbox %s failed: %s",
				id, dbx.FailureReason,
			)
		default:
			return fmt.Errorf(
				"runloop: devbox %s reached %q instead "+
					"of running", id, dbx.Status,
			)
		}
	}
}
