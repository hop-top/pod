package computeruse

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// A process has to be executing on the pod to draw on the pod's
// framebuffer (ADR-014). These tests pin the shape that lets it: the
// command reaches the Connector, it carries the live stack's DISPLAY,
// it survives the Exec call, and every missing precondition refuses
// with a corrective envelope rather than running blind.

// --- fakes: nothing here shells out or opens a socket ---------------

// fakeConn records every command handed to Exec and replays canned
// answers. It is the assertion surface: what this runner promises is
// which script it sends and through which transport.
type fakeConn struct {
	Commands []string
	// ExecErr fails every Exec after the command is recorded.
	ExecErr error
	// Stderr is returned alongside ExecErr.
	Stderr string
	// ssh is what SSHConfig() answers. Nil models docker, which
	// reaches a shell with no SSH at all.
	ssh *domain.SSHConfig
	// forwards is what CanForward() answers.
	forwards bool
}

func (c *fakeConn) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.Commands = append(c.Commands, cmd)
	if c.ExecErr != nil {
		return "", c.Stderr, c.ExecErr
	}
	return "", "", nil
}

func (c *fakeConn) Upload(context.Context, string, string) error   { return nil }
func (c *fakeConn) Download(context.Context, string, string) error { return nil }

func (c *fakeConn) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return nil, errors.New("fakeConn: no forward")
}

func (c *fakeConn) SSHConfig() *domain.SSHConfig { return c.ssh }

func (c *fakeConn) CanForward() bool { return c.forwards }

// last returns the most recent command, failing when none was sent.
func (c *fakeConn) last(t *testing.T) string {
	t.Helper()
	if len(c.Commands) == 0 {
		t.Fatal("nothing reached Connector.Exec")
	}
	return c.Commands[len(c.Commands)-1]
}

// fixedStack is a probe that answers from a canned stack, so a test
// pins the DISPLAY without a pod, a marker file, or a transport.
type fixedStack struct {
	Stack Stack
	Live  bool
	Err   error
}

func (f fixedStack) LiveStack(
	context.Context, *domain.Pod, domain.Connector,
) (Stack, bool, error) {
	return f.Stack, f.Live, f.Err
}

// --- fixtures --------------------------------------------------------

// oddStack is deliberately display 7, not the package default of 1.
//
// Reading opts.Display, DefaultDisplay, or a hardcoded ":1" instead of
// the live stack all produce ":1" here, so every one of them fails the
// DISPLAY assertions below. A stack on display 1 would have made those
// assertions vacuous.
func oddStack() Stack {
	return Stack{
		Display: 7,
		VNCPort: VNCBasePort + 7,
		WebPort: DefaultWebPort,
	}
}

func execPod(name string, computerUse bool) *domain.Pod {
	return &domain.Pod{
		Name: name,
		ID:   name + "-id",
		Spec: domain.PodSpec{ComputerUse: computerUse},
	}
}

// sshConn is the SSH-capable, forwarding transport most adapters have.
func sshConn() *fakeConn {
	return &fakeConn{
		ssh:      &domain.SSHConfig{Host: "h", User: "u", Port: 22},
		forwards: true,
	}
}

// liveRunner is a runner over a stack that is up on display 7.
func liveRunner() *DisplayRunner {
	return &DisplayRunner{
		Stack: fixedStack{Stack: oddStack(), Live: true},
	}
}

func browserSpec() ProcessSpec {
	return ProcessSpec{
		Name:    "browser",
		Command: "chromium --no-sandbox https://example.invalid",
	}
}

// envelopeOf unwraps err into the structured envelope, failing when it
// is not one. A refusal that is not envelope-shaped is a refusal the
// CLI cannot render.
func envelopeOf(t *testing.T, err error) *output.Error {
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

// --- the command reaches the transport ------------------------------

// The whole point of the shape: the command runs on the pod, through
// the Connector, not on the user's machine.
func TestStartSendsTheCommandThroughTheConnector(t *testing.T) {
	conn := sshConn()
	spec := browserSpec()

	if _, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, spec,
	); err != nil {
		t.Fatalf("Start: %v", err)
	}

	script := conn.last(t)
	if !strings.Contains(script, spec.Command) {
		t.Errorf("script %q does not carry the command %q",
			script, spec.Command)
	}
}

// --- DISPLAY comes from the live stack ------------------------------

// The exported DISPLAY must be the stack's own, byte for byte. Stack
// is the single source: display.go's start script exports the same
// value, and TestStartScriptExportsTheStackDisplay pins those two
// together so they cannot drift.
func TestStartExportsTheLiveStackDisplay(t *testing.T) {
	for _, display := range []int{3, 7, 11} {
		stack := Stack{
			Display: display,
			VNCPort: VNCBasePort + display,
			WebPort: DefaultWebPort,
		}
		conn := sshConn()
		runner := &DisplayRunner{
			Stack: fixedStack{Stack: stack, Live: true},
		}

		proc, err := runner.Start(
			context.Background(), execPod("rig", true), conn,
			browserSpec(),
		)
		if err != nil {
			t.Fatalf("display %d: Start: %v", display, err)
		}

		want := "export DISPLAY=" + stack.DisplayEnv()
		if script := conn.last(t); !strings.Contains(script, want) {
			t.Errorf("display %d: script missing %q:\n%s",
				display, want, script)
		}
		if proc.Display != stack.DisplayEnv() {
			t.Errorf("display %d: reported %q, want %q",
				display, proc.Display, stack.DisplayEnv())
		}
	}
}

// A stack on a non-default display must not be reported as the
// default. This is the assertion that catches reading DefaultDisplay
// or opts.Display in place of the live stack.
func TestStartIgnoresTheDefaultDisplay(t *testing.T) {
	conn := sshConn()
	if _, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, browserSpec(),
	); err != nil {
		t.Fatalf("Start: %v", err)
	}

	script := conn.last(t)
	stray := "DISPLAY=" + (Stack{Display: DefaultDisplay}).DisplayEnv()
	if strings.Contains(script, stray) {
		t.Errorf("script exports the default %q over the live "+
			"stack's %q:\n%s",
			stray, oddStack().DisplayEnv(), script)
	}
}

// --- the process outlives the Exec call ------------------------------

// A browser that dies when Exec returns is useless. The detach
// mechanism has to be in the emitted command: a new session, no
// controlling terminal, backgrounded, with the PID recorded so
// teardown has a handle.
func TestStartDetachesTheProcessFromTheExecCall(t *testing.T) {
	conn := sshConn()
	spec := browserSpec()

	proc, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, spec,
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	script := conn.last(t)
	for _, want := range []string{
		"setsid",       // new session: no controlling terminal
		"nohup",        // and no SIGHUP if setsid is absent
		"< /dev/null",  // stdin cannot block on a dead terminal
		"&",            // backgrounded, so the shell can exit
		"echo $! > ",   // the PID is recorded
		spec.pidFile(), // ...where teardown looks for it
		spec.logFile(), // output survives the call
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script missing %q:\n%s", want, script)
		}
	}
	if proc.PIDFile != spec.pidFile() {
		t.Errorf("PIDFile = %q, want %q", proc.PIDFile, spec.pidFile())
	}
	if !strings.HasPrefix(proc.PIDFile, StateDir) {
		t.Errorf("PIDFile %q is not under the stack state dir %q",
			proc.PIDFile, StateDir)
	}
}

// --- refusals --------------------------------------------------------

func TestStartRefusals(t *testing.T) {
	tests := []struct {
		name     string
		pod      *domain.Pod
		conn     domain.Connector
		runner   *DisplayRunner
		spec     ProcessSpec
		wantCode string
		wantExit int
		wantFix  string
		// wantExec is whether anything should have reached the pod.
		// Every refusal here is a preflight: nothing runs.
		wantExec bool
	}{
		{
			// No capability: fixed at create time, so the fix is a
			// new pod, never a restart.
			name:     "no capability",
			pod:      execPod("plain", false),
			conn:     sshConn(),
			runner:   liveRunner(),
			spec:     browserSpec(),
			wantCode: output.CodeUsage,
			wantExit: 2,
			wantFix:  "--computer-use",
		},
		{
			// Capable but nothing running: `pod start` owns the
			// stack, so `pod start` is the fix. A different cause
			// needs a different envelope.
			name: "capable but no live stack",
			pod:  execPod("rig", true),
			conn: sshConn(),
			runner: &DisplayRunner{
				Stack: fixedStack{Live: false},
			},
			spec:     browserSpec(),
			wantCode: output.CodeNotFound,
			wantExit: 3,
			wantFix:  "pod start rig",
		},
		{
			// No transport at all: running it locally instead is
			// exactly the confusion ADR-014 forbids.
			name:     "no transport",
			pod:      execPod("rig", true),
			conn:     nil,
			runner:   liveRunner(),
			spec:     browserSpec(),
			wantCode: output.CodeGeneric,
			wantExit: 1,
			wantFix:  "pod ps",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.runner.Start(
				context.Background(), tc.pod, tc.conn, tc.spec,
			)
			env := envelopeOf(t, err)
			if env.Code != tc.wantCode || env.ExitCode != tc.wantExit {
				t.Errorf("envelope = %s/%d, want %s/%d",
					env.Code, env.ExitCode, tc.wantCode, tc.wantExit)
			}
			if !strings.Contains(env.Message, tc.pod.Name) {
				t.Errorf("message %q does not echo the pod name %q",
					env.Message, tc.pod.Name)
			}
			if !strings.Contains(env.SuggestedFix, tc.wantFix) {
				t.Errorf("fix %q does not name %q",
					env.SuggestedFix, tc.wantFix)
			}
			if conn, ok := tc.conn.(*fakeConn); ok && !tc.wantExec {
				if len(conn.Commands) != 0 {
					t.Errorf("refused, yet ran %v on the pod",
						conn.Commands)
				}
			}
		})
	}
}

// The two refusals must not collapse into one: a pod that has to be
// recreated and a pod that has to be started need different fixes, and
// a caller that cannot tell them apart tells the user the wrong thing.
func TestCapabilityAndStackRefusalsDiffer(t *testing.T) {
	_, capErr := liveRunner().Start(
		context.Background(), execPod("plain", false), sshConn(),
		browserSpec(),
	)
	_, stackErr := (&DisplayRunner{
		Stack: fixedStack{Live: false},
	}).Start(
		context.Background(), execPod("plain", true), sshConn(),
		browserSpec(),
	)

	capEnv, stackEnv := envelopeOf(t, capErr), envelopeOf(t, stackErr)
	if capEnv.Code == stackEnv.Code {
		t.Errorf("both refusals carry code %s", capEnv.Code)
	}
	if capEnv.ExitCode == stackEnv.ExitCode {
		t.Errorf("both refusals exit %d", capEnv.ExitCode)
	}
	if capEnv.SuggestedFix == stackEnv.SuggestedFix {
		t.Errorf("both refusals suggest %q", capEnv.SuggestedFix)
	}
}

// A runner wired with no probe cannot know a stack is up, so it must
// refuse rather than assume the default display.
func TestStartWithoutAProbeRefuses(t *testing.T) {
	conn := sshConn()
	_, err := (&DisplayRunner{}).Start(
		context.Background(), execPod("rig", true), conn, browserSpec(),
	)
	env := envelopeOf(t, err)
	if env.Code != output.CodeNotFound {
		t.Errorf("envelope = %s, want %s", env.Code, output.CodeNotFound)
	}
	if len(conn.Commands) != 0 {
		t.Errorf("ran %v with no known display", conn.Commands)
	}
}

// A probe that fails is not an absent stack: it is a pod that could
// not be asked, and swallowing it would start a process blind.
func TestStartSurfacesAProbeFailure(t *testing.T) {
	boom := errors.New("probe exploded")
	conn := sshConn()
	_, err := (&DisplayRunner{
		Stack: fixedStack{Err: boom},
	}).Start(
		context.Background(), execPod("rig", true), conn, browserSpec(),
	)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the probe failure", err)
	}
	if len(conn.Commands) != 0 {
		t.Errorf("ran %v after the probe failed", conn.Commands)
	}
}

// --- transport-agnosticism -------------------------------------------

// A non-forwarding, non-SSH connector is exactly the docker shape, and
// it is the one the showcase runs on. Executing on the pod needs a
// shell, not a tunnel, so this must work rather than be refused: the
// forwarding gate belongs to the viewer, which is a different question.
func TestStartWorksOverANonForwardingConnector(t *testing.T) {
	conn := &fakeConn{ssh: nil, forwards: false}
	if domain.CanForward(conn) {
		t.Fatal("fixture forwards; it must not")
	}
	if conn.SSHConfig() != nil {
		t.Fatal("fixture has an SSHConfig; it must not")
	}

	proc, err := liveRunner().Start(
		context.Background(), execPod("box", true), conn, browserSpec(),
	)
	if err != nil {
		t.Fatalf("Start over a non-forwarding transport: %v", err)
	}
	if proc.Display != oddStack().DisplayEnv() {
		t.Errorf("Display = %q, want %q",
			proc.Display, oddStack().DisplayEnv())
	}
	if len(conn.Commands) != 1 {
		t.Fatalf("Commands = %v, want exactly one", conn.Commands)
	}
}

// The probe reads the stack off the same transport, so a docker pod is
// asked the same question every other pod is.
func TestConnectorProbeReadsTheMarkerOffTheConnector(t *testing.T) {
	conn := &markerConn{out: "7 5907 6080\n"}
	stack, ok, err := ConnectorProbe{}.LiveStack(
		context.Background(), execPod("box", true), conn,
	)
	if err != nil || !ok {
		t.Fatalf("LiveStack = %v, %v, %v; want a live stack",
			stack, ok, err)
	}
	if stack.Display != 7 {
		t.Errorf("Display = %d, want 7", stack.Display)
	}
	if len(conn.Commands) == 0 ||
		!strings.Contains(conn.Commands[0], MarkerFile) {
		t.Errorf("probe %v did not read the marker file", conn.Commands)
	}
}

// A pod with no stack answers non-zero. That is an absent stack, not a
// broken pod: ok is false and err is nil, matching Provisioner.Health.
//
// The fixture returns a well-formed marker line *alongside* the error,
// which is what a stale marker plus a dead display actually looks like:
// `read` succeeds and prints, `xdpyinfo` fails, and the script's `set
// -e` carries the failure out. Parsing that output anyway would report
// a live stack on display 7 that nothing is serving — so an empty
// stdout here would have made this test vacuous.
func TestConnectorProbeTreatsAFailedExecAsNoStack(t *testing.T) {
	conn := &markerConn{
		out: "7 5907 6080\n",
		err: errors.New("exit status 1"),
	}
	_, ok, err := ConnectorProbe{}.LiveStack(
		context.Background(), execPod("box", true), conn,
	)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if ok {
		t.Error("reported a live stack from a failed probe")
	}
}

// markerConn answers the health script with canned marker output.
type markerConn struct {
	fakeConn
	out string
	err error
}

func (c *markerConn) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.Commands = append(c.Commands, cmd)
	return c.out, "", c.err
}

// --- spec validation --------------------------------------------------

// The live stack owns DISPLAY. A caller that sets it too would decide
// which framebuffer to draw on from stale knowledge.
func TestStartRejectsACallerSuppliedDisplay(t *testing.T) {
	conn := sshConn()
	spec := browserSpec()
	spec.Env = []string{"DISPLAY=:99"}

	_, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, spec,
	)
	if err == nil {
		t.Fatal("accepted a caller-supplied DISPLAY")
	}
	if !strings.Contains(err.Error(), "DISPLAY") {
		t.Errorf("err %v does not name DISPLAY", err)
	}
	if len(conn.Commands) != 0 {
		t.Errorf("ran %v with a contested DISPLAY", conn.Commands)
	}
}

// Extra environment does reach the process — the pod-side assistant
// will need model wiring the same way a local agent does.
func TestStartExportsExtraEnvironment(t *testing.T) {
	conn := sshConn()
	spec := browserSpec()
	spec.Env = []string{"OPENAI_BASE_URL=http://localhost:8741/v1"}

	if _, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, spec,
	); err != nil {
		t.Fatalf("Start: %v", err)
	}
	script := conn.last(t)
	if !strings.Contains(script, "export "+spec.Env[0]) {
		t.Errorf("script %q does not export %q", script, spec.Env[0])
	}
}

func TestStartRejectsAnUnusableSpec(t *testing.T) {
	tests := []struct {
		name string
		spec ProcessSpec
	}{
		{"no name", ProcessSpec{Command: "true"}},
		{"no command", ProcessSpec{Name: "browser"}},
		{"blank command", ProcessSpec{Name: "browser", Command: "  "}},
		{"path in name", ProcessSpec{
			Name: "../../etc/passwd", Command: "true",
		}},
		{"space in name", ProcessSpec{
			Name: "web browser", Command: "true",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			conn := sshConn()
			if _, err := liveRunner().Start(
				context.Background(), execPod("rig", true), conn, tc.spec,
			); err == nil {
				t.Fatal("accepted an unusable spec")
			}
			if len(conn.Commands) != 0 {
				t.Errorf("ran %v from an unusable spec", conn.Commands)
			}
		})
	}
}

// --- transport failure -----------------------------------------------

// A failed exec is a failed launch, reported with what the pod said.
// Returning a PodProcess for a process that never started would hand
// the caller a pid file that does not exist.
func TestStartSurfacesAnExecFailure(t *testing.T) {
	conn := sshConn()
	conn.ExecErr = errors.New("exit status 127")
	conn.Stderr = "chromium: command not found"

	proc, err := liveRunner().Start(
		context.Background(), execPod("rig", true), conn, browserSpec(),
	)
	if err == nil {
		t.Fatal("Start reported success for a failed exec")
	}
	if proc.PIDFile != "" {
		t.Errorf("returned a process %+v for a failed exec", proc)
	}
	for _, want := range []string{"rig", "browser", "command not found"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err %v does not mention %q", err, want)
		}
	}
}

// A nil pod reaches callers that never resolved one. It must refuse,
// not dereference.
func TestStartNilPodDoesNotPanic(t *testing.T) {
	if _, err := liveRunner().Start(
		context.Background(), nil, sshConn(), browserSpec(),
	); err == nil {
		t.Fatal("accepted a nil pod")
	}
}
