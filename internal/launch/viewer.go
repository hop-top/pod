package launch

import (
	"context"
	"errors"
	"fmt"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// ViewerToolName is the registry key for the viewer tool. It is a
// tool under `pod launch`, never a verb of its own (ADR-014).
const ViewerToolName = "viewer"

// BrowserOpener opens a URL in the user's browser. It is an
// interface rather than a direct exec call so no test ever launches
// a real browser.
type BrowserOpener interface {
	Open(ctx context.Context, url string) error
}

// SessionLookup reads the locally recorded viewer session for a pod.
// Satisfied by *computeruse.SessionStore.
type SessionLookup interface {
	Get(podID string) (computeruse.Session, error)
}

// TerminalAttacher builds the SSH arguments that attach a read-only
// client to the pod's tmux session. Satisfied by *ssh.TmuxManager
// through the cli wiring, which supplies the session name.
type TerminalAttacher interface {
	AttachReadOnly(
		ctx context.Context,
		cfg *domain.SSHConfig,
		session string,
	) ([]string, error)
}

// ViewerLauncher opens a view onto a running pod. It never
// provisions: the display stack belongs to `pod start` and the tmux
// session to the agent, so every missing precondition here is a
// corrective envelope rather than an implicit write.
type ViewerLauncher struct {
	// Sessions reads the recorded GUI session. Required for the
	// GUI view, unused by the terminal view.
	Sessions SessionLookup
	// Opener opens the view URL. Required unless NoOpen is set.
	Opener BrowserOpener
	// Tmux builds the read-only attach arguments for --terminal.
	Tmux TerminalAttacher
	// TmuxSession names the pod's agent session.
	TmuxSession func(pod *domain.Pod) string
	// SSHConfig returns the pod's SSH transport, or nil when the
	// adapter has none.
	SSHConfig func(pod *domain.Pod) *domain.SSHConfig
	// Runner attaches the terminal view to the local terminal.
	Runner Runner
	// Out receives the view URL under --no-open.
	Out func(format string, args ...any)
}

// Launch opens the requested view onto pod.
func (l *ViewerLauncher) Launch(
	ctx context.Context,
	pod *domain.Pod,
	opts LaunchOptions,
) error {
	if pod == nil {
		return fmt.Errorf("viewer: nil pod")
	}
	if opts.Viewer.Terminal {
		return l.launchTerminal(ctx, pod)
	}
	return l.launchGUI(ctx, pod, opts)
}

// launchGUI opens the browser at the forwarded local URL.
//
// The capability check comes first and the live-stack check second,
// because the two failures need different fixes: a pod that never
// declared computer-use has to be recreated, while a declared one
// only has to be started.
func (l *ViewerLauncher) launchGUI(
	ctx context.Context,
	pod *domain.Pod,
	opts LaunchOptions,
) error {
	if !pod.Spec.ComputerUse {
		return errNoCapability(pod.Name)
	}

	sess, err := l.session(pod)
	if err != nil {
		return err
	}

	url := sess.ViewURL()
	if url == "" {
		return errNoStack(pod.Name)
	}

	if opts.Viewer.NoOpen {
		l.printf("%s\n", url)
		return nil
	}
	if l.Opener == nil {
		return &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"no browser opener configured for pod %q", pod.Name),
			SuggestedFix: "re-run with `--no-open` to print the view URL instead",
			ExitCode:     1,
		}
	}
	if err := l.Opener.Open(ctx, url); err != nil {
		return &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"open view for pod %q at %s: %v", pod.Name, url, err),
			SuggestedFix: "re-run with `--no-open` and open the URL yourself",
			ExitCode:     1,
		}
	}
	l.printf("Viewing pod %q at %s\n", pod.Name, url)
	return nil
}

// session returns the recorded GUI session for a pod, translating
// "nothing recorded" into the same corrective envelope a stale
// record with no URL produces.
//
// The nil-store guard is deliberately redundant with the caller's
// empty-URL check — a zero Session yields no URL either way. It
// stays because it names the condition where it is true rather than
// leaving the caller's branch to absorb two unrelated causes.
func (l *ViewerLauncher) session(
	pod *domain.Pod,
) (computeruse.Session, error) {
	if l.Sessions == nil {
		return computeruse.Session{}, errNoStack(pod.Name)
	}
	sess, err := l.Sessions.Get(pod.ID)
	if err != nil {
		if errors.Is(err, computeruse.ErrNoSession) {
			return computeruse.Session{}, errNoStack(pod.Name)
		}
		return computeruse.Session{}, err
	}
	return sess, nil
}

// launchTerminal attaches a read-only tmux client to the pod's agent
// session.
//
// It deliberately does not gate on ComputerUse: the terminal view
// needs tmux over SSH and nothing else, so it works on a pod created
// without the capability (US-0122 scenario 3).
func (l *ViewerLauncher) launchTerminal(
	ctx context.Context,
	pod *domain.Pod,
) error {
	if l.Tmux == nil || l.TmuxSession == nil {
		return fmt.Errorf(
			"viewer: no tmux manager configured for pod %q", pod.Name)
	}

	cfg := l.sshConfig(pod)
	if cfg == nil {
		return errNoTransport(pod.Name, "terminal view")
	}

	args, err := l.Tmux.AttachReadOnly(
		ctx, cfg, l.TmuxSession(pod),
	)
	if err != nil {
		return err
	}
	if l.Runner == nil {
		return fmt.Errorf(
			"viewer: no runner configured for pod %q", pod.Name)
	}

	sshArgs := append(
		[]string{fmt.Sprintf("%s@%s", cfg.User, cfg.Host)}, args...,
	)
	return l.Runner.Interactive(ctx, "ssh", sshArgs...)
}

func (l *ViewerLauncher) sshConfig(pod *domain.Pod) *domain.SSHConfig {
	if l.SSHConfig == nil {
		return nil
	}
	return l.SSHConfig(pod)
}

func (l *ViewerLauncher) printf(format string, args ...any) {
	if l.Out == nil {
		return
	}
	l.Out(format, args...)
}

// errNoCapability rejects a GUI view on a pod that never declared
// computer-use. The capability is fixed at create time, so the fix
// is a new pod, not a restart.
func errNoCapability(podName string) error {
	return &output.Error{
		Code: output.CodeUsage,
		Message: fmt.Sprintf(
			"pod %q has no computer-use capability", podName),
		SuggestedFix: "recreate it with `pod create " + podName +
			" --computer-use`, or watch the terminal with " +
			"`pod launch viewer --terminal`",
		ExitCode: 2,
	}
}

// errNoStack rejects a GUI view on a capable pod whose display stack
// is not up. `pod start` owns the stack, so it owns the fix.
func errNoStack(podName string) error {
	return &output.Error{
		Code: output.CodeNotFound,
		Message: fmt.Sprintf(
			"no display stack running for pod %q", podName),
		SuggestedFix: "run `pod start " + podName +
			"` to bring the display stack up, then retry",
		ExitCode: 3,
	}
}

// errNoTransport rejects any view on a pod whose adapter carries no
// SSH transport. Both views are nothing but that transport, so this
// has to fail loudly rather than hand back a dead URL.
func errNoTransport(podName, what string) error {
	return &output.Error{
		Code: output.CodeGeneric,
		Message: fmt.Sprintf(
			"pod %q has no SSH transport; %s needs one",
			podName, what),
		SuggestedFix: "recreate the pod on an SSH-capable provider " +
			"(run `pod adapter list` to see them)",
		ExitCode: 1,
	}
}
