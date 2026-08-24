// Package runloop implements the pod adapter for Runloop devboxes
// (https://docs.runloop.ai) as a pure-Go HTTP client against the
// published REST API — no vendor SDK.
//
// Contract provenance: the request/response shapes in this package
// are hand-derived from Runloop's published OpenAPI document,
//
//	https://docs.runloop.ai/openapi-specs/stainless-processed-openapi.json
//	fetched 2026-08-22, openapi 3.1.0, info.version 0.1, 130 paths
//	sha256 d57d3a134d1872c237972db8034bb5c14bb37ea6449656dcbdcd49798402e36e
//
// Live drift, measured 2026-08-22 against api.runloop.ai: the
// spec still lists execute_sync, but the live service 408s it for
// any command whose process group lingers ("The execute_sync
// command is deprecated... use execute_async") while still
// serving short commands. Exec therefore rides execute_async +
// executions polling exclusively; nothing here may depend on
// execute_sync.
//
// The adapter consumes 12 of those 130 paths, which is why the
// client is hand-written rather than generated: a codegen pass
// over the full spec would drag in ~119 unused operations (
// blueprints, benchmarks, agents, storage objects, ...) worth of
// types to review and keep in sync. Re-fetch the spec and diff the
// hash above when Runloop behavior drifts; re-record test shapes
// on change.
package runloop

import "context"

// Devbox statuses the adapter branches on, verbatim from the
// spec's DevboxViewStatus enum. The full enum also carries
// scheduled (deprecated), queued, provisioning, initializing,
// suspending and resuming; the adapter treats everything outside
// the four below as "still in flight".
const (
	StatusRunning   = "running"
	StatusSuspended = "suspended"
	StatusFailure   = "failure"
	StatusShutdown  = "shutdown"
)

// Execution statuses, verbatim from the spec's
// DevboxExecutionStatus enum and confirmed live: queued ->
// running -> completed. A command that leaves background
// children (daemon starts) stays "running" indefinitely even
// after its shell exits — measured live; bound every wait.
const (
	ExecQueued    = "queued"
	ExecRunning   = "running"
	ExecCompleted = "completed"
)

// Devbox is the subset of the spec's DevboxView the adapter
// consumes.
type Devbox struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	FailureReason string `json:"failure_reason"`
}

// ExecResult is the spec's DevboxAsyncExecutionDetailView,
// shapes confirmed live: stdout/stderr/exit_status stay null
// until the execution completes, so ExitStatus is a pointer —
// nil means "not finished", never "exited 0".
type ExecResult struct {
	DevboxID    string `json:"devbox_id"`
	ExecutionID string `json:"execution_id"`
	Status      string `json:"status"`
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	ExitStatus  *int   `json:"exit_status"`
}

// SSHKey is the spec's DevboxCreateSshKeyView. The endpoint
// returns the devbox's existing key pair — it does not mint a new
// one per call — so materializing it is idempotent.
type SSHKey struct {
	URL        string `json:"url"`
	User       string `json:"ssh_user"`
	PrivateKey string `json:"ssh_private_key"`
}

// CreateParams is the subset of the spec's DevboxCreateParameters
// (with nested LaunchParameters flattened) that the adapter
// threads through.
type CreateParams struct {
	// Name is an optional user-visible devbox name.
	Name string

	// Environment sets environment variables inside the devbox.
	Environment map[string]string

	// BlueprintName selects the latest successfully built
	// Blueprint with that name. Empty means Runloop's default
	// devbox image.
	BlueprintName string

	// KeepAliveSeconds bounds the devbox lifetime
	// (launch_parameters.keep_alive_time_seconds). Zero omits the
	// field, leaving Runloop's server-side default of 1 hour;
	// the documented maximum is 48 hours (172800).
	KeepAliveSeconds int64

	// ResourceSize picks a preset (X_SMALL .. XX_LARGE). Empty
	// leaves Runloop's default (SMALL: 1 vCPU, 2 GiB RAM).
	ResourceSize string
}

// RunloopClient abstracts the Runloop devbox HTTP API for
// testability. Production code provides an HTTP-backed
// implementation; tests supply a fake.
type RunloopClient interface {
	// CreateDevbox provisions a devbox. The returned devbox is
	// typically still provisioning; use WaitForStatus.
	CreateDevbox(
		ctx context.Context, params CreateParams,
	) (*Devbox, error)

	// GetDevbox fetches a devbox by ID.
	GetDevbox(
		ctx context.Context, id string,
	) (*Devbox, error)

	// WaitForStatus long-polls until the devbox reaches any of
	// the given statuses. The server bounds one call at 30s and
	// answers 408 when the wait expires, which the client maps to
	// ErrWaitTimeout so callers can keep polling.
	WaitForStatus(
		ctx context.Context,
		id string,
		statuses []string,
		timeoutSec int,
	) (*Devbox, error)

	// SuspendDevbox snapshots the disk and releases compute.
	SuspendDevbox(
		ctx context.Context, id string,
	) (*Devbox, error)

	// ResumeDevbox boots a suspended devbox from its disk
	// snapshot.
	ResumeDevbox(
		ctx context.Context, id string,
	) (*Devbox, error)

	// ShutdownDevbox permanently terminates a devbox.
	ShutdownDevbox(
		ctx context.Context, id string,
	) (*Devbox, error)

	// KeepAlive refreshes the devbox's keep-alive lifetime
	// window.
	KeepAlive(ctx context.Context, id string) error

	// ExecuteAsync starts a shell command and returns
	// immediately with an execution id to poll. The live API
	// deprecates execute_sync (408 on lingering process groups),
	// so this is the only way commands run.
	ExecuteAsync(
		ctx context.Context, id, cmd string,
	) (*ExecResult, error)

	// GetExecution fetches the current state of an execution.
	GetExecution(
		ctx context.Context,
		devboxID, executionID string,
	) (*ExecResult, error)

	// WaitForExecution long-polls until the execution reaches
	// any of the given statuses. The server bounds one call at
	// 25s and answers 408 on expiry, mapped to ErrWaitTimeout so
	// callers keep polling.
	WaitForExecution(
		ctx context.Context,
		devboxID, executionID string,
		statuses []string,
		timeoutSec int,
	) (*ExecResult, error)

	// UploadFile writes data to path on the devbox filesystem.
	// Relative paths resolve against the devbox user's home.
	UploadFile(
		ctx context.Context,
		id, path string,
		data []byte,
	) error

	// DownloadFile reads path from the devbox filesystem.
	DownloadFile(
		ctx context.Context, id, path string,
	) ([]byte, error)

	// CreateSSHKey returns the devbox's SSH credentials: host
	// URL, Linux user and PEM private key.
	CreateSSHKey(
		ctx context.Context, id string,
	) (*SSHKey, error)
}
