package e2b

import "context"

// SandboxInfo holds metadata returned by the E2B API.
type SandboxInfo struct {
	ID       string `json:"sandboxId"`
	Template string `json:"templateId"`
	Status   string `json:"status"`
}

// E2BClient abstracts the E2B sandbox HTTP API for
// testability. Production code provides an HTTP-backed
// implementation; tests supply a fake.
type E2BClient interface {
	CreateSandbox(
		ctx context.Context,
		template string,
		timeoutSec int,
	) (*SandboxInfo, error)

	KillSandbox(
		ctx context.Context,
		sandboxID string,
	) error

	GetSandbox(
		ctx context.Context,
		sandboxID string,
	) (*SandboxInfo, error)

	ListSandboxes(
		ctx context.Context,
	) ([]SandboxInfo, error)

	// Exec runs a command inside the sandbox.
	Exec(
		ctx context.Context,
		sandboxID string,
		cmd string,
	) (stdout, stderr string, err error)

	// Upload sends a local file to the sandbox filesystem.
	Upload(
		ctx context.Context,
		sandboxID string,
		path string,
		data []byte,
	) error

	// Download reads a file from the sandbox filesystem.
	Download(
		ctx context.Context,
		sandboxID string,
		path string,
	) ([]byte, error)
}
