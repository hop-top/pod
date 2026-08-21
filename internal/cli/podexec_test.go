package cli

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// StartOnDisplay is the seam the showcase runner calls. What it owes
// its caller is pod resolution through the ordinary path and the
// computeruse refusals passed through intact — never a top-level verb.

func browserProcess() computeruse.ProcessSpec {
	return computeruse.ProcessSpec{
		Name:    "browser",
		Command: "chromium --no-sandbox about:blank",
	}
}

// cliEnvelope unwraps err into the structured envelope the process
// renders.
func cliEnvelope(t *testing.T, err error) *output.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected a refusal, got nil")
	}
	var e *output.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v is not a structured envelope", err)
	}
	return e
}

// A pod that never declared the capability is refused with the usage
// envelope, not started blind. The mock adapter is the only pod the CLI
// suite can create, and it reaches a shell, so this exercises the real
// preflight rather than a transport failure.
func TestStartOnDisplayRefusesAPodWithoutTheCapability(t *testing.T) {
	app := cuApp(t)
	createPlain(t, app, "plain")

	_, err := app.StartOnDisplay(
		context.Background(), "plain", browserProcess(),
	)
	env := cliEnvelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %s/%d, want USAGE/2", env.Code, env.ExitCode)
	}
	if !strings.Contains(env.SuggestedFix, "--computer-use") {
		t.Errorf("fix %q does not name the flag", env.SuggestedFix)
	}
}

// A capable pod whose stack is not up gets the other envelope: the mock
// connector answers every exec, so the health probe reads no marker and
// the refusal is the `pod start` one.
func TestStartOnDisplayRefusesACapablePodWithNoStack(t *testing.T) {
	app := cuApp(t)
	createCU(t, app, "rig")

	_, err := app.StartOnDisplay(
		context.Background(), "rig", browserProcess(),
	)
	env := cliEnvelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %s/%d, want NOT_FOUND/3",
			env.Code, env.ExitCode)
	}
	if !strings.Contains(env.SuggestedFix, "pod start rig") {
		t.Errorf("fix %q does not name the fix", env.SuggestedFix)
	}
}

// --- the happy path proves the probe actually runs -------------------

// liveStackAdapter wraps the mock adapter with a connector that answers
// the health probe with a real marker line, so the seam has a pod whose
// stack is up. Without it every StartOnDisplay ends in the same
// no-stack refusal and a seam wired with no probe at all would be
// indistinguishable from one wired correctly.
type liveStackAdapter struct {
	domain.Adapter
	conn *liveStackConn
}

func (a *liveStackAdapter) Connect(
	ctx context.Context, id string,
) (domain.Connector, error) {
	if _, err := a.Adapter.Connect(ctx, id); err != nil {
		return nil, err
	}
	return a.conn, nil
}

// liveStackConn reports a stack on display 9 — not the package default
// of 1, so an implementation that guessed the default is caught.
type liveStackConn struct {
	Commands []string
}

func (c *liveStackConn) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.Commands = append(c.Commands, cmd)
	if strings.Contains(cmd, computeruse.MarkerFile) {
		return "9 5909 6080\n", "", nil
	}
	return "", "", nil
}

func (c *liveStackConn) Upload(context.Context, string, string) error {
	return nil
}

func (c *liveStackConn) Download(context.Context, string, string) error {
	return nil
}

func (c *liveStackConn) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return nil, errors.New("liveStackConn: no forward")
}

func (c *liveStackConn) SSHConfig() *domain.SSHConfig { return nil }

func (c *liveStackConn) CanForward() bool { return false }

// liveApp returns an app whose mock pods report a live stack.
func liveApp(t *testing.T) (*App, *liveStackConn) {
	t.Helper()
	comp := testComponents(t)
	base := comp.Registry.MustGet(domain.ProviderMock)
	conn := &liveStackConn{}
	comp.Registry.Register(&liveStackAdapter{Adapter: base, conn: conn})
	return New(comp), conn
}

// On a capable pod with a live stack, the seam starts the process: the
// probe reaches the transport, the DISPLAY comes back off the marker,
// and the detached command follows on the same transport.
func TestStartOnDisplayStartsOnALiveStack(t *testing.T) {
	app, conn := liveApp(t)
	createCU(t, app, "rig")

	proc, err := app.StartOnDisplay(
		context.Background(), "rig", browserProcess(),
	)
	if err != nil {
		t.Fatalf("StartOnDisplay: %v", err)
	}

	// Display 9 is the marker's, not DefaultDisplay's.
	if proc.Display != ":9" {
		t.Errorf("Display = %q, want %q from the live marker",
			proc.Display, ":9")
	}

	var probed, started bool
	for _, cmd := range conn.Commands {
		if strings.Contains(cmd, computeruse.MarkerFile) {
			probed = true
		}
		if strings.Contains(cmd, browserProcess().Command) {
			started = true
			if !strings.Contains(cmd, "export DISPLAY=:9") {
				t.Errorf("start command %q lacks the live DISPLAY", cmd)
			}
		}
	}
	if !probed {
		t.Errorf("the stack was never probed over the transport: %v",
			conn.Commands)
	}
	if !started {
		t.Errorf("the command never reached the transport: %v",
			conn.Commands)
	}
}

// An unknown pod fails resolution before any display question is asked.
func TestStartOnDisplayRefusesAnUnknownPod(t *testing.T) {
	app := cuApp(t)

	_, err := app.StartOnDisplay(
		context.Background(), "ghost", browserProcess(),
	)
	env := cliEnvelope(t, err)
	if env.Code != output.CodeNotFound {
		t.Fatalf("envelope = %s, want NOT_FOUND", env.Code)
	}
	if !strings.Contains(env.Message, "ghost") {
		t.Errorf("message %q does not echo the failing input",
			env.Message)
	}
}

// The seam must not have grown a verb: the surface is the eleven
// commands `capabilities` reports, and a pod-side exec is not one.
func TestStartOnDisplayAddsNoTopLevelVerb(t *testing.T) {
	app := cuApp(t)
	for _, c := range app.Root.Cmd.Commands() {
		switch c.Name() {
		case "exec", "run", "display", "podexec":
			t.Errorf("pod-side exec leaked a top-level verb %q",
				c.Name())
		}
	}
}
