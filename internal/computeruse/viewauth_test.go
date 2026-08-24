package computeruse

import (
	"context"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

// TestStartScriptsKeepThePlaintextSecret pins the fix for a viewer
// nobody could open: Xvnc offers only VncAuth, so a password is
// mandatory, but the plaintext was generated inside a pipe and
// discarded. The owner then met a prompt with nothing to type.
//
// The plaintext is kept beside the rfbauth blob, mode 600, so the
// view URL can carry it and the human never types anything.
func TestStartScriptsKeepThePlaintextSecret(t *testing.T) {
	opts := StackOptions{}.resolve()
	stack := Stack{
		Display: opts.Display,
		VNCPort: VNCBasePort + opts.Display,
		WebPort: opts.WebPort,
	}
	for _, b := range backends() {
		t.Run(string(b.name()), func(t *testing.T) {
			s := b.start(opts, stack)
			if !strings.Contains(s, SecretFile) {
				t.Errorf("start script never writes %s:\n%s",
					SecretFile, s)
			}
			if !strings.Contains(s, "chmod 600 "+SecretFile) {
				t.Errorf("secret is not mode 600:\n%s", s)
			}
		})
	}
}

// TestHealthScriptReportsTheSecret pins that the probe returns it:
// a later `pod show` has no other way to rebuild a working URL.
func TestHealthScriptReportsTheSecret(t *testing.T) {
	if !strings.Contains(healthScript(), SecretFile) {
		t.Errorf("health probe never reads the secret:\n%s",
			healthScript())
	}
}

// TestParseHealthReadsTheSecret keeps the marker parse working with
// the extra field.
func TestParseHealthReadsTheSecret(t *testing.T) {
	stack, ok, err := parseHealth("1 5901 6080 s3cr3t\n")
	if err != nil || !ok {
		t.Fatalf("parseHealth: ok=%v err=%v", ok, err)
	}
	if stack.Secret != "s3cr3t" {
		t.Errorf("Secret = %q; want s3cr3t", stack.Secret)
	}
	if stack.Display != 1 || stack.VNCPort != 5901 {
		t.Errorf("stack mis-parsed: %+v", stack)
	}
}

// TestParseHealthWithoutASecretStillWorks keeps a stack started by an
// older pod readable: it reports three fields, not four.
func TestParseHealthWithoutASecretStillWorks(t *testing.T) {
	stack, ok, err := parseHealth("1 5901 6080\n")
	if err != nil || !ok {
		t.Fatalf("parseHealth: ok=%v err=%v", ok, err)
	}
	if stack.Secret != "" {
		t.Errorf("Secret = %q; want empty", stack.Secret)
	}
	if stack.Display != 1 || stack.WebPort != 6080 {
		t.Errorf("stack mis-parsed: %+v", stack)
	}
}

// TestViewURLCarriesTheSecret is the whole point: the URL must open
// straight onto the framebuffer with no prompt.
func TestViewURLCarriesTheSecret(t *testing.T) {
	s := Session{Mode: ModeGUI, LocalPort: 62088, Secret: "s3cr3t"}
	got := s.ViewURL()

	if !strings.Contains(got, "autoconnect=true") {
		t.Errorf("URL does not autoconnect: %s", got)
	}
	// The secret must ride in the fragment: a fragment is never
	// sent to the server, so it stays out of request logs.
	frag := got[strings.Index(got, "#")+1:]
	if !strings.Contains(frag, "password=s3cr3t") {
		t.Errorf("secret is not in the fragment: %s", got)
	}
	if q := got[:strings.Index(got, "#")]; strings.Contains(q, "s3cr3t") {
		t.Errorf("secret leaked into the query string: %s", got)
	}
}

// TestViewURLWithoutASecretPrompts keeps the older shape working: no
// secret means the plain URL, and noVNC asks.
func TestViewURLWithoutASecretPrompts(t *testing.T) {
	s := Session{Mode: ModeGUI, LocalPort: 62088}
	if got := s.ViewURL(); strings.Contains(got, "#") {
		t.Errorf("URL carries a fragment with no secret: %s", got)
	}
}

// TestEnsureReturnsTheSecretAfterStarting pins the gap that made the
// fix invisible end to end: the password is generated ON the pod, so
// a freshly started stack only learns it by reading back. Returning
// the locally-built Stack left Secret empty, and the view URL fell
// back to the prompting form on exactly the path a first `pod start`
// takes.
func TestEnsureReturnsTheSecretAfterStarting(t *testing.T) {
	client := &fakeSSHClient{
		Responses: []fakeResponse{
			// No stack at first: the probe fails, so Ensure starts one.
			{Match: "xdpyinfo -display", Out: "", Err: errProbe},
			{Match: ": pod-computer-use-probe",
				Out: "Xvnc\nvncpasswd\nnovnc_proxy\n"},
		},
	}
	p := NewProvisioner(client)

	// After the start script runs, the pod answers the probe with
	// the secret it just generated.
	started := false
	client.Fallback = fakeResponse{Out: ""}
	conn := &scriptedConn{f: client, onStart: func() { started = true },
		afterStart: func() string {
			if started {
				return "1 5901 6080 podsecret\n"
			}
			return ""
		}}

	stack, err := p.Ensure(context.Background(), testPod(), conn)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if stack.Secret != "podsecret" {
		t.Errorf("Secret = %q; want podsecret — a started stack must "+
			"report the password the pod generated", stack.Secret)
	}
}

// scriptedConn answers the health probe differently before and after
// the start script has run.
type scriptedConn struct {
	f          *fakeSSHClient
	onStart    func()
	afterStart func() string
}

func (c *scriptedConn) Exec(
	ctx context.Context, script string,
) (string, string, error) {
	if strings.Contains(script, "Xvnc :") ||
		strings.Contains(script, "Xvfb :") {
		if c.onStart != nil {
			c.onStart()
		}
		return "", "", nil
	}
	if strings.Contains(script, "xdpyinfo -display") {
		if out := c.afterStart(); out != "" {
			return out, "", nil
		}
		return "", "", errProbe
	}
	return c.f.ExecConn(ctx, script)
}

func (c *scriptedConn) Upload(context.Context, string, string) error {
	return nil
}

func (c *scriptedConn) Download(context.Context, string, string) error {
	return nil
}

func (c *scriptedConn) Close() error { return nil }

func (c *scriptedConn) SSHConfig() *domain.SSHConfig { return nil }

func (c *scriptedConn) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (c *scriptedConn) CanForward() bool { return true }
