package modal

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// CreateParams collects everything the adapter asks of the
// backend when provisioning a sandbox. It is deliberately not
// the SDK's parameter struct: the adapter's tests drive a fake
// against this type, and the SDK translation lives in one
// place (toSDKParams) where it can be asserted directly.
type CreateParams struct {
	// AppName is the Modal App the sandbox is created under.
	// Every Modal sandbox belongs to an App; the production
	// client creates the App on first use.
	AppName string

	// Image is the registry image the sandbox boots from,
	// e.g. "debian:bookworm-slim".
	Image string

	// GPU is Modal's GPU reservation string: "T4", "A100:2",
	// "A100-80GB:4". Empty means no GPU.
	GPU string

	// CPUCores requests fractional physical cores. Zero keeps
	// the provider default.
	CPUCores float64

	// MemoryMiB requests memory. Zero keeps the provider
	// default.
	MemoryMiB int

	// Timeout is the sandbox's maximum lifetime. The remote
	// side terminates the sandbox when it expires, so an
	// orphaned sandbox self-terminates instead of billing
	// forever. Always set by the adapter.
	Timeout time.Duration

	// IdleTimeout terminates the sandbox after this much time
	// without activity. Always set by the adapter.
	IdleTimeout time.Duration

	// Env is injected into the sandbox as environment
	// variables.
	Env map[string]string

	// UnencryptedPorts declares container ports Modal exposes
	// through its tunnel infrastructure.
	//
	// SECURITY: every port listed here becomes a PUBLIC,
	// UNAUTHENTICATED internet endpoint (a raw TCP socket on
	// *.modal.host) for the sandbox's whole lifetime. Anyone
	// who learns the host:port can connect; Modal performs no
	// authentication on unencrypted tunnels. The adapter only
	// fills this from the explicit modal.unencrypted_ports
	// override, never on its own — declaring a port is the
	// user acknowledging that exposure.
	UnencryptedPorts []int

	// Tags label the sandbox in Modal's dashboard and List
	// filters. The adapter records the pod name here rather
	// than as the sandbox Name, because Modal names are
	// unique per App and a recreate under the same pod name
	// must not collide with a terminating predecessor.
	Tags map[string]string
}

// ExecResult carries a finished remote command.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// ModalClient abstracts the Modal control plane for
// testability. Production code provides an SDK-backed
// implementation (SDKClient); tests supply a fake.
type ModalClient interface {
	// CreateSandbox provisions a sandbox and returns its ID.
	CreateSandbox(
		ctx context.Context,
		params CreateParams,
	) (string, error)

	// TerminateSandbox stops and removes a sandbox.
	TerminateSandbox(
		ctx context.Context,
		sandboxID string,
	) error

	// Exec runs cmd through the sandbox's shell and reports
	// output plus the native exit code.
	Exec(
		ctx context.Context,
		sandboxID string,
		cmd string,
	) (ExecResult, error)

	// Upload copies a local file into the sandbox filesystem.
	Upload(
		ctx context.Context,
		sandboxID string,
		localPath, remotePath string,
	) error

	// Download copies a sandbox file to the local filesystem.
	Download(
		ctx context.Context,
		sandboxID string,
		remotePath, localPath string,
	) error

	// TunnelAddr resolves the public socket Modal assigned to
	// a container port declared in UnencryptedPorts at create
	// time. Ports never declared have no tunnel and must
	// error.
	TunnelAddr(
		ctx context.Context,
		sandboxID string,
		containerPort int,
	) (host string, port int, err error)
}

// CredentialsConfigured reports whether Modal credentials are
// discoverable, which is the whole discovery condition for this
// adapter — there is no binary to probe. It mirrors the SDK's
// own resolution order: the MODAL_TOKEN_ID/MODAL_TOKEN_SECRET
// pair, or a ~/.modal.toml written by `modal token new`.
//
// It deliberately does not validate the credentials; discovery
// answers "is it configured", and a bad token surfaces as an
// auth error on first use, where it can name the operation that
// failed.
func CredentialsConfigured() bool {
	if os.Getenv("MODAL_TOKEN_ID") != "" &&
		os.Getenv("MODAL_TOKEN_SECRET") != "" {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(home, ".modal.toml"))
	return err == nil
}
