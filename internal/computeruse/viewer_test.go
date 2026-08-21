package computeruse

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/domain"
)

// fakeConnector stands in for a pod transport. cfg nil is the marker
// for an adapter with no SSH transport, exactly as the mock adapter
// reports itself.
type fakeConnector struct {
	cfg      *domain.SSHConfig
	forwards [][2]int
	closer   io.Closer
	err      error
}

func (f *fakeConnector) Exec(
	context.Context, string,
) (string, string, error) {
	return "", "", nil
}

func (f *fakeConnector) Upload(context.Context, string, string) error {
	return nil
}

func (f *fakeConnector) Download(
	context.Context, string, string,
) error {
	return nil
}

func (f *fakeConnector) Forward(
	_ context.Context, local, remote int,
) (io.Closer, error) {
	f.forwards = append(f.forwards, [2]int{local, remote})
	if f.err != nil {
		return nil, f.err
	}
	return f.closer, nil
}

func (f *fakeConnector) SSHConfig() *domain.SSHConfig { return f.cfg }

type recordingCloser struct{ closed bool }

func (c *recordingCloser) Close() error {
	c.closed = true
	return nil
}

func tunnelable() *fakeConnector {
	return &fakeConnector{
		cfg:    &domain.SSHConfig{Host: "10.0.0.1", User: "pod"},
		closer: &recordingCloser{},
	}
}

func liveStack() Stack {
	return Stack{
		Display: DefaultDisplay,
		VNCPort: VNCBasePort + DefaultDisplay,
		WebPort: DefaultWebPort,
	}
}

func TestCanTunnel(t *testing.T) {
	tests := []struct {
		name string
		conn domain.Connector
		want bool
	}{
		{"nil connector", nil, false},
		{"no ssh config", &fakeConnector{}, false},
		{"ssh capable", tunnelable(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanTunnel(tt.conn); got != tt.want {
				t.Errorf("CanTunnel = %v, want %v",
					got, tt.want)
			}
		})
	}
}

// TestCanTunnelRejectsTheMockAdapter runs against the real mock
// connector, which is what the whole test suite runs on: its
// SSHConfig() is nil and its Forward is a no-op, so a GUI view over it
// would hand back a URL nothing serves.
func TestCanTunnelRejectsTheMockAdapter(t *testing.T) {
	adapter := mock.New(nil, nil)
	ctx := context.Background()

	_, conn, err := adapter.Create(ctx, domain.PodSpec{
		Provider: domain.ProviderMock,
		Name:     "my-rig",
	})
	if err != nil {
		t.Fatalf("mock create: %v", err)
	}
	if CanTunnel(conn) {
		t.Fatal("CanTunnel = true for the mock adapter")
	}

	// And the package refuses rather than panicking on the nil
	// SSHConfig.
	if _, err := OpenTunnel(
		ctx, conn, "my-rig", 16080, liveStack(),
	); !errors.Is(err, ErrNoTunnel) {
		t.Errorf("OpenTunnel err = %v, want ErrNoTunnel", err)
	}
}

func TestOpenTunnel(t *testing.T) {
	conn := tunnelable()
	stack := liveStack()

	closer, err := OpenTunnel(
		context.Background(), conn, "my-rig", 16080, stack)
	if err != nil {
		t.Fatalf("OpenTunnel: %v", err)
	}
	if closer == nil {
		t.Fatal("OpenTunnel returned a nil closer")
	}

	if len(conn.forwards) != 1 {
		t.Fatalf("forwards = %d, want 1", len(conn.forwards))
	}
	if want := [2]int{16080, DefaultWebPort}; conn.forwards[0] != want {
		t.Errorf("forward = %v, want %v", conn.forwards[0], want)
	}

	if err := closer.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if rc, ok := conn.closer.(*recordingCloser); ok && !rc.closed {
		t.Error("closing the tunnel did not stop the forward")
	}
}

func TestOpenTunnelErrors(t *testing.T) {
	tests := []struct {
		name      string
		conn      domain.Connector
		localPort int
		stack     Stack
		wantIs    error
		wantMsg   string
	}{
		{
			name:      "nil connector",
			conn:      nil,
			localPort: 16080,
			stack:     liveStack(),
			wantIs:    ErrNoTunnel,
		},
		{
			name:      "connector without ssh",
			conn:      &fakeConnector{},
			localPort: 16080,
			stack:     liveStack(),
			wantIs:    ErrNoTunnel,
			wantMsg:   "no SSH transport",
		},
		{
			name:      "no local port",
			conn:      tunnelable(),
			localPort: 0,
			stack:     liveStack(),
			wantMsg:   "invalid local port",
		},
		{
			name:      "stack has no web port",
			conn:      tunnelable(),
			localPort: 16080,
			stack:     Stack{Display: 1, VNCPort: 5901},
			wantMsg:   "no noVNC port",
		},
		{
			name: "forward fails",
			conn: &fakeConnector{
				cfg: &domain.SSHConfig{Host: "10.0.0.1"},
				err: errors.New("ssh: connect refused"),
			},
			localPort: 16080,
			stack:     liveStack(),
			wantMsg:   "connect refused",
		},
		{
			name: "forward returns no closer",
			conn: &fakeConnector{
				cfg: &domain.SSHConfig{Host: "10.0.0.1"},
			},
			localPort: 16080,
			stack:     liveStack(),
			wantIs:    ErrNoTunnel,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			closer, err := OpenTunnel(
				context.Background(), tt.conn, "my-rig",
				tt.localPort, tt.stack)
			if err == nil {
				t.Fatal("OpenTunnel succeeded, want an error")
			}
			if closer != nil {
				t.Error("OpenTunnel returned a closer with an error")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("err = %v, want %v", err, tt.wantIs)
			}
			if tt.wantMsg != "" &&
				!strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want it to mention %q",
					err, tt.wantMsg)
			}
			if !strings.Contains(err.Error(), "my-rig") {
				t.Errorf("err does not name the pod: %v", err)
			}
		})
	}
}
