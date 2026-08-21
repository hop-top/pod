package mock

import (
	"context"
	"io"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time checks. The mock declares PortForwarder so its
// refusal is pinned by the type system rather than left to an
// omission a later edit could reverse by accident.
var (
	_ poddomain.Connector     = (*mockConnector)(nil)
	_ poddomain.PortForwarder = (*mockConnector)(nil)
)

// mockConnector is a no-op Connector for testing.
type mockConnector struct{}

func (c *mockConnector) Exec(_ context.Context, cmd string) (string, string, error) {
	return "mock-stdout: " + cmd, "", nil
}

func (c *mockConnector) Upload(_ context.Context, _, _ string) error   { return nil }
func (c *mockConnector) Download(_ context.Context, _, _ string) error { return nil }

func (c *mockConnector) Forward(_ context.Context, _, _ int) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

// CanForward reports false. Forward hands back a closer over no
// tunnel, so a view opened on the mock would name a local port
// nothing listens on. The whole test suite runs on this adapter;
// a true here would let every display path claim success against
// a transport that carries nothing.
func (c *mockConnector) CanForward() bool { return false }

func (c *mockConnector) SSHConfig() *poddomain.SSHConfig { return nil }
