package sprites

import (
	"context"
	"io"
)

// SpriteConfig carries the resources requested at create time.
// Mirrors the SDK's SpriteConfig so the seam stays SDK-free.
type SpriteConfig struct {
	CPUs      int
	RAMMB     int
	StorageGB int
	Region    string
}

// SpriteInfo holds metadata returned by the Sprites API.
type SpriteInfo struct {
	Name   string
	Status string
	Region string
	URL    string
}

// SpritesClient abstracts the Sprites control surface for
// testability. Production code wraps the official Go SDK
// (github.com/superfly/sprites-go); tests supply a fake.
type SpritesClient interface {
	// CreateSprite provisions a sprite addressed by name.
	CreateSprite(
		ctx context.Context,
		name string,
		cfg SpriteConfig,
	) error

	// GetSprite fetches a sprite's metadata by name.
	GetSprite(
		ctx context.Context,
		name string,
	) (*SpriteInfo, error)

	// DeleteSprite destroys a sprite and its storage.
	DeleteSprite(
		ctx context.Context,
		name string,
	) error

	// Exec runs a shell command inside the sprite. Reaching
	// the sprite wakes it if suspended (warm or cold).
	Exec(
		ctx context.Context,
		name string,
		cmd string,
	) (stdout, stderr string, err error)

	// ReadFile reads a file from the sprite filesystem.
	ReadFile(
		ctx context.Context,
		name string,
		path string,
	) ([]byte, error)

	// WriteFile writes a file to the sprite filesystem.
	WriteFile(
		ctx context.Context,
		name string,
		path string,
		data []byte,
	) error

	// ProxyPort opens a local loopback listener tunnelled to
	// the sprite's port. Close the returned Closer to stop.
	ProxyPort(
		ctx context.Context,
		name string,
		localPort, remotePort int,
	) (io.Closer, error)
}
