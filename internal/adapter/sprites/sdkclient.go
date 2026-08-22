package sprites

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	spritesgo "github.com/superfly/sprites-go"
)

// The production wiring, verified against sprites-go v0.1.0 and
// docs.sprites.dev (API v0.0.1-rc48):
//
// Control plane (api.sprites.dev, auth via
// `Authorization: Bearer $SPRITE_TOKEN`):
//
//	POST   /v1/sprites        create -> 201
//	GET    /v1/sprites/{name} get    -> 200 (404 -> "sprite not found")
//	DELETE /v1/sprites/{name} delete -> 200/204
//
// Errors come back as {"error": <code>, "message": <string>}
// (sprites-go APIError).
//
// Data plane: exec, filesystem, and the TCP proxy ride WebSocket
// control channels the SDK owns end to end; there is no REST
// fallback for them, which is why those wrapper methods stay
// thin and are exercised live rather than against httptest.
//
// Suspend note: API v0.0.1-rc48 exposes NO suspend/wake verbs.
// Sprites go warm (memory frozen) after ~30s idle and cold later
// on their own; any request wakes them (warm 100-500ms, cold
// 1-2s). Adapter.Start/Stop document how pod maps onto that.

// Compile-time check.
var _ SpritesClient = (*SDKClient)(nil)

// SDKOption configures an SDKClient.
type SDKOption func(*sdkConfig)

type sdkConfig struct {
	baseURL string
}

// WithBaseURL overrides the control-plane base URL
// (httptest servers, staging).
func WithBaseURL(u string) SDKOption {
	return func(c *sdkConfig) { c.baseURL = u }
}

// SDKClient is the production SpritesClient, backed by the
// official Go SDK. Lifecycle CRUD is plain REST under the hood;
// exec/files/proxy ride the SDK's WebSocket channels.
type SDKClient struct {
	c *spritesgo.Client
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
	cfg := &sdkConfig{}
	for _, o := range opts {
		o(cfg)
	}
	var sdkOpts []spritesgo.Option
	if cfg.baseURL != "" {
		sdkOpts = append(
			sdkOpts, spritesgo.WithBaseURL(cfg.baseURL),
		)
	}
	return &SDKClient{
		c: spritesgo.New(token, sdkOpts...),
	}, nil
}

func (s *SDKClient) CreateSprite(
	ctx context.Context,
	name string,
	cfg SpriteConfig,
) error {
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
	return err
}

func (s *SDKClient) GetSprite(
	ctx context.Context,
	name string,
) (*SpriteInfo, error) {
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
}

func (s *SDKClient) DeleteSprite(
	ctx context.Context,
	name string,
) error {
	return s.c.DeleteSprite(ctx, name)
}

// Exec runs cmd through `sh -c` on the sprite. The SDK models
// remote commands as exec.Cmd; a non-zero exit surfaces as
// *spritesgo.ExitError, which is folded into err with the
// captured streams still returned so callers see what the
// command printed before failing.
func (s *SDKClient) Exec(
	ctx context.Context,
	name string,
	cmd string,
) (string, string, error) {
	c := s.c.Sprite(name).CommandContext(
		ctx, "sh", "-c", cmd,
	)
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	if err != nil {
		var exit *spritesgo.ExitError
		if errors.As(err, &exit) {
			return stdout.String(), stderr.String(),
				fmt.Errorf(
					"exit code %d", exit.ExitCode(),
				)
		}
		return stdout.String(), stderr.String(), err
	}
	return stdout.String(), stderr.String(), nil
}

func (s *SDKClient) ReadFile(
	ctx context.Context,
	name string,
	path string,
) ([]byte, error) {
	res, err := s.c.Sprite(name).FsReadControl(ctx, path)
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

func (s *SDKClient) WriteFile(
	ctx context.Context,
	name string,
	path string,
	data []byte,
) error {
	_, err := s.c.Sprite(name).FsWriteControl(
		ctx, path, data,
	)
	return err
}

// ProxyPort opens the SDK's TCP proxy. The local end is bound
// with net.Listen("tcp", "localhost:<port>") inside sprites-go
// v0.1.0 (proxy.go, createProxySession), so it listens on
// loopback only — no public exposure of the tunnelled port.
func (s *SDKClient) ProxyPort(
	ctx context.Context,
	name string,
	localPort, remotePort int,
) (io.Closer, error) {
	return s.c.ProxyPort(
		ctx, name, localPort, remotePort,
	)
}
