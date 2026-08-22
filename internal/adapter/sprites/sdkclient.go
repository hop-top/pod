package sprites

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	spritesgo "github.com/superfly/sprites-go"
)

// The production wiring, verified LIVE against api.sprites.dev
// (API v0.0.1-rc48, 2026-08-22) with sprites-go v0.1.0:
//
// Control plane (api.sprites.dev, auth via
// `Authorization: Bearer $SPRITE_TOKEN`):
//
//	POST   /v1/sprites        create -> 201
//	GET    /v1/sprites/{name} get    -> 200 (404 -> "sprite not found")
//	DELETE /v1/sprites/{name} delete -> 200/204
//
// KNOWN SDK BUG (sprites-go v0.1.0, still present on main at
// 4b8e7b5, 2026-08-21): the SDK's pooled "control channel"
// protocol has drifted from the live server. Exec ops on it
// still work, but fs.read/fs.write ops never get a reply —
// FsWriteControl/FsReadControl block forever in
// conn.ws.ReadMessage() with no read deadline and no ctx check
// after checkout (filesystem_control.go), hanging the caller
// until process death — and the control-channel proxy op is
// equally unanswered: ProxySession.handleConnection prefers it,
// its handshake blocks on the session ctx, and the code returns
// without falling back to the legacy path, so a tunnel accepts
// connections that never carry a byte (proxy.go). All measured
// live 2026-08-22: exec answered in <300ms on the same sprite
// while fs.* and proxy ops sat unanswered for 45s+.
//
// The dedicated per-operation endpoints all work, so this
// client sidesteps the drifted protocol wholesale:
//
//   - WithDisableControl() forces exec onto the dedicated
//     /v1/sprites/{name}/exec WebSocket (verified: output +
//     ExitError intact) and the proxy onto the dedicated
//     /v1/sprites/{name}/proxy WebSocket (verified: end-to-end
//     bytes, remote HTTP 200 through the loopback tunnel).
//   - Files ride the plain-REST fs endpoints (GET /fs/read,
//     PUT /fs/write with workingDir) through the SDK's
//     Filesystem(), which honors ctx end to end.
//
// Belt and braces, every call here goes through bounded(): a
// default deadline is applied when the caller brought none, and
// the SDK call runs on a goroutine raced against the context so
// even a ctx-ignoring SDK regression returns a deadline error
// naming the operation and sprite instead of wedging the CLI.
// (The goroutine leaks on that path; a leak beats a hang in a
// short-lived process.)

// Compile-time check.
var _ SpritesClient = (*SDKClient)(nil)

// fsWorkingDir anchors relative file paths. Matches the sprite
// user's home, which is also what the SDK's control-op file
// helpers defaulted to.
const fsWorkingDir = "/home/sprite"

// Default deadlines applied by bounded() when the incoming ctx
// carries none. Exec gets a long leash — user commands may
// legitimately run for minutes; lifecycle and file ops are
// seconds-scale API calls.
const (
	defaultOpTimeout   = 2 * time.Minute
	defaultExecTimeout = 10 * time.Minute
)

// readFileCtx is the ctx-aware read the concrete *spriteFS
// implements beyond the exported FS interface.
type readFileCtx interface {
	ReadFileContext(
		ctx context.Context, name string,
	) ([]byte, error)
}

// SDKOption configures an SDKClient.
type SDKOption func(*sdkConfig)

type sdkConfig struct {
	baseURL     string
	opTimeout   time.Duration
	execTimeout time.Duration
}

// WithBaseURL overrides the control-plane base URL
// (httptest servers, staging).
func WithBaseURL(u string) SDKOption {
	return func(c *sdkConfig) { c.baseURL = u }
}

// WithOpTimeout overrides the default deadline for lifecycle and
// file operations whose caller context has none.
func WithOpTimeout(d time.Duration) SDKOption {
	return func(c *sdkConfig) { c.opTimeout = d }
}

// WithExecTimeout overrides the default deadline for Exec calls
// whose caller context has none.
func WithExecTimeout(d time.Duration) SDKOption {
	return func(c *sdkConfig) { c.execTimeout = d }
}

// SDKClient is the production SpritesClient, backed by the
// official Go SDK. Lifecycle CRUD and files are plain REST under
// the hood; exec rides the SDK's WebSocket channels.
type SDKClient struct {
	c           *spritesgo.Client
	opTimeout   time.Duration
	execTimeout time.Duration
}

// NewSDKClient builds an SDKClient from a Sprites API token.
func NewSDKClient(
	token string, opts ...SDKOption,
) (*SDKClient, error) {
	if token == "" {
		return nil, fmt.Errorf(
			"sprites: token must not be empty",
		)
	}
	cfg := &sdkConfig{
		opTimeout:   defaultOpTimeout,
		execTimeout: defaultExecTimeout,
	}
	for _, o := range opts {
		o(cfg)
	}
	// Control channel disabled: the pooled protocol drifted from
	// the live server (fs and proxy ops never answered — see the
	// package comment above); the dedicated per-op endpoints are
	// the paths verified to work.
	sdkOpts := []spritesgo.Option{
		spritesgo.WithDisableControl(),
	}
	if cfg.baseURL != "" {
		sdkOpts = append(
			sdkOpts, spritesgo.WithBaseURL(cfg.baseURL),
		)
	}
	c := spritesgo.New(token, sdkOpts...)

	// The ctx-aware file read lives on the concrete *spriteFS,
	// not the FS interface. Verify it here so an SDK upgrade
	// that drops it fails at construction, not mid-download
	// (falling back to the ctx-free ReadFile would reopen the
	// unbounded-hang class this file exists to close).
	if _, ok := c.Sprite("probe").
		Filesystem().(readFileCtx); !ok {
		return nil, fmt.Errorf(
			"sprites: SDK filesystem lost " +
				"ReadFileContext; refusing unbounded reads",
		)
	}

	return &SDKClient{
		c:           c,
		opTimeout:   cfg.opTimeout,
		execTimeout: cfg.execTimeout,
	}, nil
}

// bounded runs fn raced against ctx. When ctx carries no
// deadline, fallback is applied first. If fn ignores
// cancellation and wedges — the exact failure mode of the SDK's
// control-channel file ops — the caller still gets a deadline
// error naming op and sprite while the goroutine is abandoned.
func bounded[T any](
	ctx context.Context,
	fallback time.Duration,
	op, sprite string,
	fn func(ctx context.Context) (T, error),
) (T, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, fallback)
		defer cancel()
	}

	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := fn(ctx)
		done <- result{v, err}
	}()

	select {
	case r := <-done:
		if r.err != nil {
			// Keep fn's partial value: Exec relies on captured
			// stdout/stderr surviving an exit-code error.
			return r.v, fmt.Errorf(
				"sprites: %s sprite %q: %w",
				op, sprite, r.err,
			)
		}
		return r.v, nil
	case <-ctx.Done():
		var zero T
		return zero, fmt.Errorf(
			"sprites: %s sprite %q: %w",
			op, sprite, ctx.Err(),
		)
	}
}

func (s *SDKClient) CreateSprite(
	ctx context.Context,
	name string,
	cfg SpriteConfig,
) error {
	_, err := bounded(ctx, s.opTimeout, "create", name,
		func(ctx context.Context) (struct{}, error) {
			var sdkCfg *spritesgo.SpriteConfig
			if cfg != (SpriteConfig{}) {
				sdkCfg = &spritesgo.SpriteConfig{
					CPUs:      cfg.CPUs,
					RamMB:     cfg.RAMMB,
					StorageGB: cfg.StorageGB,
					Region:    cfg.Region,
				}
			}
			_, err := s.c.CreateSprite(ctx, name, sdkCfg)
			return struct{}{}, err
		})
	return err
}

func (s *SDKClient) GetSprite(
	ctx context.Context,
	name string,
) (*SpriteInfo, error) {
	return bounded(ctx, s.opTimeout, "get", name,
		func(ctx context.Context) (*SpriteInfo, error) {
			sp, err := s.c.GetSprite(ctx, name)
			if err != nil {
				return nil, err
			}
			return &SpriteInfo{
				Name:   sp.Name(),
				Status: sp.Status,
				Region: sp.PrimaryRegion,
				URL:    sp.URL,
			}, nil
		})
}

func (s *SDKClient) DeleteSprite(
	ctx context.Context,
	name string,
) error {
	_, err := bounded(ctx, s.opTimeout, "delete", name,
		func(ctx context.Context) (struct{}, error) {
			return struct{}{}, s.c.DeleteSprite(ctx, name)
		})
	return err
}

// Exec runs cmd through `sh -c` on the sprite over the dedicated
// exec WebSocket (verified live: output and exit frames answer
// in well under a second). The SDK models remote commands as
// exec.Cmd; a non-zero exit surfaces as *spritesgo.ExitError,
// folded into err with the captured streams still returned so
// callers see what the command printed before failing.
func (s *SDKClient) Exec(
	ctx context.Context,
	name string,
	cmd string,
) (string, string, error) {
	type streams struct{ stdout, stderr string }
	r, err := bounded(ctx, s.execTimeout, "exec on", name,
		func(ctx context.Context) (streams, error) {
			c := s.c.Sprite(name).CommandContext(
				ctx, "sh", "-c", cmd,
			)
			var stdout, stderr bytes.Buffer
			c.Stdout = &stdout
			c.Stderr = &stderr
			err := c.Run()
			out := streams{stdout.String(), stderr.String()}
			if err != nil {
				var exit *spritesgo.ExitError
				if errors.As(err, &exit) {
					return out, fmt.Errorf(
						"exit code %d", exit.ExitCode(),
					)
				}
				return out, err
			}
			return out, nil
		})
	return r.stdout, r.stderr, err
}

func (s *SDKClient) ReadFile(
	ctx context.Context,
	name string,
	path string,
) ([]byte, error) {
	return bounded(ctx, s.opTimeout, "read file on", name,
		func(ctx context.Context) ([]byte, error) {
			fsys := s.c.Sprite(name).
				FilesystemAt(fsWorkingDir)
			r, ok := fsys.(readFileCtx)
			if !ok {
				// Unreachable: NewSDKClient verified it.
				return nil, fmt.Errorf(
					"filesystem lost ReadFileContext",
				)
			}
			return r.ReadFileContext(ctx, path)
		})
}

func (s *SDKClient) WriteFile(
	ctx context.Context,
	name string,
	path string,
	data []byte,
) error {
	_, err := bounded(ctx, s.opTimeout, "write file on", name,
		func(ctx context.Context) (struct{}, error) {
			return struct{}{}, s.c.Sprite(name).
				FilesystemAt(fsWorkingDir).
				WriteFileContext(ctx, path, data, 0o644)
		})
	return err
}

// ProxyPort opens the SDK's TCP proxy. The local end is bound
// with net.Listen("tcp", "localhost:<port>") inside sprites-go
// v0.1.0 (proxy.go, createProxySession), so it listens on
// loopback only — no public exposure of the tunnelled port.
//
// Deliberately NOT wrapped in bounded(): the SDK derives the
// session's lifetime from this ctx, so a default deadline here
// would tear the tunnel down mid-use. Establishment is a local
// listen (verified live: <10ms); per-connection dials happen
// lazily and fail on their own.
func (s *SDKClient) ProxyPort(
	ctx context.Context,
	name string,
	localPort, remotePort int,
) (io.Closer, error) {
	return s.c.ProxyPort(
		ctx, name, localPort, remotePort,
	)
}
