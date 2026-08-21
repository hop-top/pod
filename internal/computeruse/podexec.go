package computeruse

import (
	"context"
	"fmt"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// DisplayRunner starts a process on the pod with the display stack's
// DISPLAY exported, which is the only shape that can draw on the
// framebuffer a viewer watches (ADR-014).
//
// Transport is domain.Connector.Exec rather than ssh.SSHClient, so the
// same path works for every adapter that can reach a shell on the pod:
// docker runs it through `docker exec`, sshonly and skypilot through
// SSH. Reaching for SSH directly would have denied docker a display it
// can serve, which is the mistake ADR-014 already records for the
// tunnelling gate.
//
// It is an internal API, not a `pod launch` tool. The showcase runner
// has to start a browser and, later, an assistant, and a user-facing
// tool would force each of those through argv parsing and a registry
// entry to reach the same three lines. Nothing here is user-facing, so
// no top-level verb and no new tool kind is added.
type DisplayRunner struct {
	// Stack reports whether a display stack is live on the pod and,
	// if so, which display it occupies. Required: the DISPLAY this
	// runner exports comes from the live stack, never from a guess
	// about the default.
	Stack StackProbe
}

// StackProbe reports the live display stack on a pod.
//
// It takes the Connector, not an *domain.SSHConfig, for the same
// reason Start does: a docker pod has no SSHConfig and would be denied
// a display it is running. ConnectorProbe adapts a *Provisioner, whose
// own transport is still SSH, onto this shape.
type StackProbe interface {
	LiveStack(
		ctx context.Context,
		pod *domain.Pod,
		conn domain.Connector,
	) (Stack, bool, error)
}

// ConnectorProbe reads the live stack off the pod through the
// Connector, using the same health script the provisioner does.
//
// It exists so the whole pod-side exec path has one transport. Sharing
// healthScript with display.go is deliberate: a second copy of the
// marker format would drift the first time either side changed it.
type ConnectorProbe struct{}

// LiveStack asks the pod whether a stack is answering.
//
// A failed exec is an absent stack, not a broken pod, exactly as in
// Provisioner.Health: the script exits non-zero precisely when the
// marker is missing or the display does not answer.
func (ConnectorProbe) LiveStack(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
) (Stack, bool, error) {
	if conn == nil {
		return Stack{}, false, nil
	}
	stdout, _, err := conn.Exec(ctx, healthScript())
	if err != nil {
		return Stack{}, false, nil
	}
	return parseHealth(stdout)
}

// PodProcess is a process started on the pod by Start.
type PodProcess struct {
	// PodID is the pod the process runs on.
	PodID string
	// Display is the DISPLAY value the process was given, e.g. ":1".
	Display string
	// PIDFile is the pod-side path holding the process's PID. It is
	// what the pod's own teardown reaps, and the only handle to the
	// process after Exec returns.
	PIDFile string
	// Command is the command line the process was started from,
	// before the backgrounding wrapper.
	Command string
}

// Start runs cmd on the pod with DISPLAY exported and returns once the
// process is running, not once it exits.
//
// The process outlives the Exec call by being detached: `setsid nohup
// <cmd> </dev/null >log 2>&1 &` puts it in a new session with no
// controlling terminal, so the shell Exec spawned can exit without
// taking it along, and its PID is recorded under StateDir. Exec returns
// as soon as the shell that spawned it does.
//
// What this does NOT do, deliberately: nothing supervises the process
// afterwards. It is not restarted if it crashes, its log is not
// streamed, and no health check confirms it ever drew anything. A
// second Start of the same name overwrites the first one's pid file and
// leaves the first process running and unreachable. The stack's teardown
// kills what the pid files name; anything the process forked past that
// is the process's own business.
func (r *DisplayRunner) Start(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
	spec ProcessSpec,
) (PodProcess, error) {
	if pod == nil {
		return PodProcess{}, fmt.Errorf(
			"computer-use: nil pod")
	}
	if conn == nil {
		return PodProcess{}, errNoExecTransport(pod.Name)
	}
	if err := spec.validate(); err != nil {
		return PodProcess{}, err
	}

	// Capability first, live stack second: the two failures need
	// different fixes, exactly as the viewer's do. A pod that never
	// declared computer-use has to be recreated; a declared one only
	// has to be started.
	if !pod.Spec.ComputerUse {
		return PodProcess{}, errNoDisplayCapability(pod.Name)
	}
	stack, err := r.liveStack(ctx, pod, conn)
	if err != nil {
		return PodProcess{}, err
	}

	proc := PodProcess{
		PodID:   pod.ID,
		Display: stack.DisplayEnv(),
		PIDFile: spec.pidFile(),
		Command: spec.Command,
	}
	script := detachScript(spec, stack)
	if _, stderr, err := conn.Exec(ctx, script); err != nil {
		return PodProcess{}, fmt.Errorf(
			"computer-use: start %q on pod %q: %w: %s",
			spec.Name, pod.Name, err, strings.TrimSpace(stderr))
	}
	return proc, nil
}

// liveStack returns the stack the pod is actually running, refusing
// when there is none. A capable pod with no stack is a `pod start`
// away from working, so that is what the envelope says.
func (r *DisplayRunner) liveStack(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
) (Stack, error) {
	if r.Stack == nil {
		return Stack{}, errNoLiveStack(pod.Name)
	}
	stack, ok, err := r.Stack.LiveStack(ctx, pod, conn)
	if err != nil {
		return Stack{}, err
	}
	if !ok {
		return Stack{}, errNoLiveStack(pod.Name)
	}
	return stack, nil
}

// ProcessSpec describes one process to start on the pod.
type ProcessSpec struct {
	// Name identifies the process in pod-side state. It names the
	// pid file and the log, so it must be a bare filename-safe
	// token. Required.
	Name string
	// Command is the shell command line to run. Required.
	Command string
	// Env is extra environment for the process, as KEY=VALUE.
	// DISPLAY is supplied by the runner and must not appear here:
	// the stack is the authority on which display exists.
	Env []string
}

func (s ProcessSpec) validate() error {
	if s.Name == "" {
		return fmt.Errorf("computer-use: process has no name")
	}
	if strings.ContainsAny(s.Name, "/ \t\n") {
		return fmt.Errorf(
			"computer-use: process name %q is not a bare token",
			s.Name)
	}
	if strings.TrimSpace(s.Command) == "" {
		return fmt.Errorf(
			"computer-use: process %q has no command", s.Name)
	}
	for _, kv := range s.Env {
		if strings.HasPrefix(kv, DisplayEnvKey+"=") {
			return fmt.Errorf(
				"computer-use: process %q sets %s itself; the live "+
					"stack owns it", s.Name, DisplayEnvKey)
		}
	}
	return nil
}

func (s ProcessSpec) pidFile() string {
	return StateDir + "/" + s.Name + ".pid"
}

func (s ProcessSpec) logFile() string {
	return StateDir + "/" + s.Name + ".log"
}

// DisplayEnvKey is the environment variable naming the X server a
// process draws on.
const DisplayEnvKey = "DISPLAY"

// detachScript renders the remote script: export the environment,
// start the command detached, record its PID.
//
// setsid puts the process in a new session, so it has no controlling
// terminal to be hung up on; nohup covers the case where setsid is
// absent from the image and the shell would otherwise SIGHUP it. Both
// are cheap and neither is sufficient alone, which is why both are
// there. stdin comes from /dev/null so a process that reads it exits
// rather than blocking forever on a terminal that is not attached.
func detachScript(spec ProcessSpec, stack Stack) string {
	steps := []string{
		"set -e",
		"mkdir -p " + StateDir,
		"export " + DisplayEnvKey + "=" + stack.DisplayEnv(),
	}
	for _, kv := range spec.Env {
		steps = append(steps, "export "+kv)
	}
	steps = append(steps,
		fmt.Sprintf(
			"setsid nohup %s < /dev/null > %s 2>&1 &",
			spec.Command, spec.logFile()),
		fmt.Sprintf("echo $! > %s", spec.pidFile()),
	)
	return strings.Join(steps, "; ")
}

// errNoDisplayCapability rejects a pod-side launch on a pod that never
// declared computer-use. The capability is fixed at create time, so
// the fix is a new pod, not a restart — the same envelope shape
// `pod launch viewer` returns for the same cause.
func errNoDisplayCapability(podName string) *output.Error {
	return &output.Error{
		Code: output.CodeUsage,
		Message: fmt.Sprintf(
			"pod %q has no computer-use capability; a process "+
				"started on it has no display to draw on", podName),
		SuggestedFix: "recreate it with `pod create " + podName +
			" --computer-use`",
		ExitCode: 2,
	}
}

// errNoLiveStack rejects a pod-side launch on a capable pod whose
// display stack is not up. `pod start` owns the stack, so it owns the
// fix.
func errNoLiveStack(podName string) *output.Error {
	return &output.Error{
		Code: output.CodeNotFound,
		Message: fmt.Sprintf(
			"no display stack running for pod %q", podName),
		SuggestedFix: "run `pod start " + podName +
			"` to bring the display stack up, then retry",
		ExitCode: 3,
	}
}

// errNoExecTransport rejects a pod-side launch with no transport to
// run it through. Nothing can be started without one, and running it
// locally instead is the exact confusion ADR-014 forbids.
func errNoExecTransport(podName string) *output.Error {
	return &output.Error{
		Code: output.CodeGeneric,
		Message: fmt.Sprintf(
			"pod %q has no transport to run a process on", podName),
		SuggestedFix: "check the pod is running with `pod ps`, then retry",
		ExitCode:     1,
	}
}
