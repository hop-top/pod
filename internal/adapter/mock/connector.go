package mock

import (
	"context"
	"io"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*mockConnector)(nil)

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

func (c *mockConnector) SSHConfig() *poddomain.SSHConfig { return nil }
