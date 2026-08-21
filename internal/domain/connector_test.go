package domain

import (
	"context"
	"io"
	"testing"
)

// declaredConnector implements both halves and answers from a
// field, standing in for any adapter that opted in.
type declaredConnector struct {
	forwards bool
	ssh      *SSHConfig
}

var (
	_ Connector     = (*declaredConnector)(nil)
	_ PortForwarder = (*declaredConnector)(nil)
)

func (c *declaredConnector) Exec(
	context.Context, string,
) (string, string, error) {
	return "", "", nil
}

func (c *declaredConnector) Upload(context.Context, string, string) error {
	return nil
}

func (c *declaredConnector) Download(context.Context, string, string) error {
	return nil
}

func (c *declaredConnector) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

// CanForward is nil-receiver safe, matching every real adapter:
// each answers from a constant, so a typed nil reports incapable
// rather than panicking.
func (c *declaredConnector) CanForward() bool {
	return c != nil && c.forwards
}

func (c *declaredConnector) SSHConfig() *SSHConfig { return c.ssh }

// quietConnector implements Connector but never declares
// PortForwarder. Its SSHConfig is non-nil so that reading it as
// capable would mean an SSH-shaped rule had crept back in.
type quietConnector struct{}

var _ Connector = (*quietConnector)(nil)

func (c *quietConnector) Exec(
	context.Context, string,
) (string, string, error) {
	return "", "", nil
}

func (c *quietConnector) Upload(context.Context, string, string) error {
	return nil
}

func (c *quietConnector) Download(context.Context, string, string) error {
	return nil
}

func (c *quietConnector) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

func (c *quietConnector) SSHConfig() *SSHConfig {
	return &SSHConfig{Host: "10.0.0.9", User: "pod"}
}

func TestCanForward(t *testing.T) {
	ssh := &SSHConfig{Host: "10.0.0.1", Port: 22, User: "pod"}

	tests := []struct {
		name string
		conn Connector
		want bool
	}{
		{"nil connector", nil, false},
		{
			// A typed nil passes the interface check and does
			// reach the method, so CanForward must answer from
			// something other than receiver state. Every real
			// adapter returns a constant; this pins the
			// requirement.
			name: "typed-nil connector",
			conn: (*declaredConnector)(nil),
			want: false,
		},
		{
			// docker: forwards, no SSH.
			name: "declares forwarding without ssh",
			conn: &declaredConnector{forwards: true},
			want: true,
		},
		{
			// e2b: neither.
			name: "declares no forwarding",
			conn: &declaredConnector{},
			want: false,
		},
		{
			// SSH is not the question being asked.
			name: "ssh but declares no forwarding",
			conn: &declaredConnector{ssh: ssh},
			want: false,
		},
		{
			name: "ssh and declares forwarding",
			conn: &declaredConnector{ssh: ssh, forwards: true},
			want: true,
		},
		{
			// Silence means incapable: a new adapter is honest
			// by default rather than optimistic.
			name: "never declared the capability",
			conn: &quietConnector{},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanForward(tt.conn); got != tt.want {
				t.Errorf("CanForward = %v, want %v",
					got, tt.want)
			}
		})
	}
}
