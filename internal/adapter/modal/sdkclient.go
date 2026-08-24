package modal

import (
	"context"
	"fmt"
	"io"
	"time"

	sdk "github.com/modal-labs/modal-client/go"
)

// Compile-time check.
var _ ModalClient = (*SDKClient)(nil)

// tunnelWait bounds how long TunnelAddr waits for Modal to
// report a sandbox's tunnels.
const tunnelWait = 30 * time.Second

// SDKClient implements ModalClient over the official Modal Go
// SDK (github.com/modal-labs/modal-client/go). The SDK speaks
// gRPC to Modal's control plane; there is no REST fallback, and
// the module is pinned to an exact version in go.mod because
// the SDK is beta and has already moved import paths once
// (libmodal -> modal-client).
type SDKClient struct {
	client *sdk.Client
}

// NewSDKClient builds a client from ambient credentials: the
// MODAL_TOKEN_ID/MODAL_TOKEN_SECRET environment variables, or
// ~/.modal.toml. Construction does not dial — gRPC connects
// lazily — so an invalid token surfaces on first use, not here.
func NewSDKClient() (*SDKClient, error) {
	c, err := sdk.NewClient()
	if err != nil {
		return nil, fmt.Errorf(
			"modal: init sdk client: %w", err,
		)
	}
	return &SDKClient{client: c}, nil
}

// toSDKParams translates adapter-level CreateParams into the
// SDK's create struct. Kept pure so tests can pin the mapping
// field by field. Command stays empty on purpose: Modal's
// server gives command-less sandboxes its default long-running
// entrypoint, which is what keeps the sandbox alive for exec.
func toSDKParams(p CreateParams) *sdk.SandboxCreateParams {
	return &sdk.SandboxCreateParams{
		CPU:              p.CPUCores,
		MemoryMiB:        p.MemoryMiB,
		GPU:              p.GPU,
		Timeout:          p.Timeout,
		IdleTimeout:      p.IdleTimeout,
		Env:              p.Env,
		UnencryptedPorts: p.UnencryptedPorts,
		Tags:             p.Tags,
	}
}

func (c *SDKClient) CreateSandbox(
	ctx context.Context,
	params CreateParams,
) (string, error) {
	app, err := c.client.Apps.FromName(
		ctx, params.AppName,
		&sdk.AppFromNameParams{CreateIfMissing: true},
	)
	if err != nil {
		return "", fmt.Errorf(
			"modal: app %q: %w", params.AppName, err,
		)
	}
	image := c.client.Images.FromRegistry(params.Image, nil)
	sb, err := c.client.Sandboxes.Create(
		ctx, app, image, toSDKParams(params),
	)
	if err != nil {
		return "", err
	}
	// Best-effort: Detach only releases this process's local
	// connection state; the sandbox itself keeps running.
	defer func() { _ = sb.Detach() }()
	return sb.SandboxID, nil
}

func (c *SDKClient) TerminateSandbox(
	ctx context.Context,
	sandboxID string,
) error {
	sb, err := c.client.Sandboxes.FromID(
		ctx, sandboxID, nil,
	)
	if err != nil {
		return err
	}
	// Terminate detaches on success itself.
	_, err = sb.Terminate(ctx, nil)
	return err
}

func (c *SDKClient) Exec(
	ctx context.Context,
	sandboxID string,
	cmd string,
) (ExecResult, error) {
	sb, err := c.client.Sandboxes.FromID(
		ctx, sandboxID, nil,
	)
	if err != nil {
		return ExecResult{}, err
	}
	defer func() { _ = sb.Detach() }()

	proc, err := sb.Exec(
		ctx, []string{"/bin/sh", "-c", cmd},
		&sdk.SandboxExecParams{
			Stdout: sdk.Pipe,
			Stderr: sdk.Pipe,
		},
	)
	if err != nil {
		return ExecResult{}, err
	}

	// Drain both streams concurrently before Wait: reading
	// them sequentially can deadlock when the unread stream's
	// buffer fills.
	type readResult struct {
		data []byte
		err  error
	}
	read := func(r io.Reader) chan readResult {
		ch := make(chan readResult, 1)
		go func() {
			data, err := io.ReadAll(r)
			ch <- readResult{data, err}
		}()
		return ch
	}
	outCh := read(proc.Stdout)
	errCh := read(proc.Stderr)

	code, err := proc.Wait(ctx, nil)
	out := <-outCh
	serr := <-errCh
	if err != nil {
		return ExecResult{}, err
	}
	if out.err != nil {
		return ExecResult{}, fmt.Errorf(
			"modal: read stdout: %w", out.err,
		)
	}
	if serr.err != nil {
		return ExecResult{}, fmt.Errorf(
			"modal: read stderr: %w", serr.err,
		)
	}
	return ExecResult{
		Stdout:   string(out.data),
		Stderr:   string(serr.data),
		ExitCode: code,
	}, nil
}

func (c *SDKClient) Upload(
	ctx context.Context,
	sandboxID string,
	localPath, remotePath string,
) error {
	sb, err := c.client.Sandboxes.FromID(
		ctx, sandboxID, nil,
	)
	if err != nil {
		return err
	}
	defer func() { _ = sb.Detach() }()
	return sb.Filesystem.CopyFromLocal(
		ctx, localPath, remotePath, nil,
	)
}

func (c *SDKClient) Download(
	ctx context.Context,
	sandboxID string,
	remotePath, localPath string,
) error {
	sb, err := c.client.Sandboxes.FromID(
		ctx, sandboxID, nil,
	)
	if err != nil {
		return err
	}
	defer func() { _ = sb.Detach() }()
	return sb.Filesystem.CopyToLocal(
		ctx, remotePath, localPath, nil,
	)
}

func (c *SDKClient) TunnelAddr(
	ctx context.Context,
	sandboxID string,
	containerPort int,
) (string, int, error) {
	sb, err := c.client.Sandboxes.FromID(
		ctx, sandboxID, nil,
	)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = sb.Detach() }()

	tunnels, err := sb.Tunnels(ctx, tunnelWait, nil)
	if err != nil {
		return "", 0, err
	}
	t, ok := tunnels[containerPort]
	if !ok {
		return "", 0, fmt.Errorf(
			"modal: sandbox has no tunnel for "+
				"container port %d", containerPort,
		)
	}
	// TCPSocket is the unencrypted (host, port) pair; it
	// errors for ports declared encrypted-only.
	host, port, err := t.TCPSocket()
	if err != nil {
		return "", 0, err
	}
	return host, port, nil
}
