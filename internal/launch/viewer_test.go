package launch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// fakeOpener records the URLs it was asked to open, so a test can
// assert a browser was NOT launched as easily as that it was.
type fakeOpener struct {
	urls []string
	err  error
}

func (f *fakeOpener) Open(_ context.Context, url string) error {
	f.urls = append(f.urls, url)
	return f.err
}

// fakeSessions serves a fixed session, or ErrNoSession when empty.
type fakeSessions struct {
	sess computeruse.Session
	has  bool
	err  error
}

func (f *fakeSessions) Get(podID string) (computeruse.Session, error) {
	if f.err != nil {
		return computeruse.Session{}, f.err
	}
	if !f.has {
		return computeruse.Session{}, fmt.Errorf(
			"%w for pod %q", computeruse.ErrNoSession, podID)
	}
	return f.sess, nil
}

// fakeAttacher stands in for ssh.TmuxManager.
type fakeAttacher struct {
	args    []string
	err     error
	gotCfg  *domain.SSHConfig
	gotSess string
}

func (f *fakeAttacher) AttachReadOnly(
	_ context.Context, cfg *domain.SSHConfig, session string,
) ([]string, error) {
	f.gotCfg = cfg
	f.gotSess = session
	return f.args, f.err
}

func viewerPod(name string, computerUse bool) *domain.Pod {
	return &domain.Pod{
		Name: name,
		ID:   name + "-id",
		Spec: domain.PodSpec{ComputerUse: computerUse},
	}
}

func liveSession(podID string, port int) computeruse.Session {
	return computeruse.Session{
		ID:        "ses_" + podID,
		PodID:     podID,
		Mode:      computeruse.ModeGUI,
		LocalPort: port,
	}
}

// asEnvelope unwraps err into the structured envelope the CLI renders.
func asEnvelope(t *testing.T, err error) *output.Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var ce interface{ AsCLIError() *output.Error }
	if !errors.As(err, &ce) {
		t.Fatalf("error %v is not a structured envelope", err)
	}
	return ce.AsCLIError()
}

func TestViewerToolIsRegistered(t *testing.T) {
	tc, err := NewRegistry().Get(ViewerToolName)
	if err != nil {
		t.Fatalf("Get viewer: %v", err)
	}
	if tc.Type != Viewer {
		t.Errorf("Type = %s, want %s", tc.Type, Viewer)
	}
	if got := Viewer.String(); got != "viewer" {
		t.Errorf("Viewer.String() = %q, want viewer", got)
	}
}

// The GUI view opens the browser at the session's forwarded URL.
func TestViewerGUIOpensBrowser(t *testing.T) {
	opener := &fakeOpener{}
	l := &ViewerLauncher{
		Sessions: &fakeSessions{
			sess: liveSession("rig-id", 6080), has: true,
		},
		Opener: opener,
	}

	if err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	want := "http://localhost:6080/vnc.html"
	if len(opener.urls) != 1 || opener.urls[0] != want {
		t.Fatalf("opened %v, want [%s]", opener.urls, want)
	}
}

// --no-open prints the URL and opens nothing.
func TestViewerNoOpenPrintsURLAndOpensNothing(t *testing.T) {
	opener := &fakeOpener{}
	var printed strings.Builder
	l := &ViewerLauncher{
		Sessions: &fakeSessions{
			sess: liveSession("rig-id", 6090), has: true,
		},
		Opener: opener,
		Out: func(format string, args ...any) {
			fmt.Fprintf(&printed, format, args...)
		},
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true),
		LaunchOptions{Viewer: ViewerOptions{NoOpen: true}},
	)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("--no-open must not open a browser, opened %v",
			opener.urls)
	}
	if !strings.Contains(printed.String(), "http://localhost:6090/vnc.html") {
		t.Fatalf("printed %q, want the view URL", printed.String())
	}
}

// A pod that never declared computer-use cannot have a GUI view, and
// the fix is a new pod, not a restart.
func TestViewerWithoutCapabilityIsCorrectiveUsageError(t *testing.T) {
	opener := &fakeOpener{}
	l := &ViewerLauncher{
		Sessions: &fakeSessions{
			sess: liveSession("plain-id", 6080), has: true,
		},
		Opener: opener,
	}

	err := l.Launch(
		context.Background(), viewerPod("plain", false), LaunchOptions{},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "plain") {
		t.Errorf("message %q must echo the failing pod", env.Message)
	}
	if !strings.Contains(env.SuggestedFix, "--computer-use") {
		t.Errorf("fix %q must point at `pod create --computer-use`",
			env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must not open a browser on refusal, opened %v",
			opener.urls)
	}
}

// A capable pod with no live stack points at `pod start`, not create.
func TestViewerWithoutStackPointsAtStart(t *testing.T) {
	opener := &fakeOpener{}
	l := &ViewerLauncher{
		Sessions: &fakeSessions{has: false},
		Opener:   opener,
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.Message, "rig") {
		t.Errorf("message %q must echo the failing pod", env.Message)
	}
	if !strings.Contains(env.SuggestedFix, "pod start rig") {
		t.Errorf("fix %q must point at `pod start`", env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must not open a browser on refusal, opened %v",
			opener.urls)
	}
}

// A recorded terminal-mode session has no URL, so the GUI view must
// treat it as no stack rather than opening an empty URL.
func TestViewerSessionWithoutURLIsNoStack(t *testing.T) {
	opener := &fakeOpener{}
	l := &ViewerLauncher{
		Sessions: &fakeSessions{
			sess: computeruse.Session{
				PodID: "rig-id", Mode: computeruse.ModeTerminal,
			},
			has: true,
		},
		Opener: opener,
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeNotFound {
		t.Fatalf("envelope = %+v, want NOT_FOUND", env)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must not open a browser, opened %v", opener.urls)
	}
}

// A launcher wired with no session store cannot know about any
// stack, so it must refuse with the same corrective envelope an
// empty store produces — never a silent empty session.
func TestViewerWithoutSessionStoreIsNoStack(t *testing.T) {
	opener := &fakeOpener{}
	l := &ViewerLauncher{Opener: opener}

	err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.SuggestedFix, "pod start rig") {
		t.Errorf("fix %q must point at `pod start`", env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must open nothing, opened %v", opener.urls)
	}
}

// A store that fails for a reason other than "no session" surfaces
// that failure rather than masquerading as a missing stack.
func TestViewerSessionStoreErrorPropagates(t *testing.T) {
	l := &ViewerLauncher{
		Sessions: &fakeSessions{err: errors.New("state file corrupt")},
		Opener:   &fakeOpener{},
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	)
	if err == nil {
		t.Fatal("expected the store failure to surface")
	}
	if !strings.Contains(err.Error(), "state file corrupt") {
		t.Fatalf("error %v must carry the store failure", err)
	}
}

// --terminal emits a read-only tmux attach over SSH.
func TestViewerTerminalAttachesReadOnly(t *testing.T) {
	runner := &fakeRunner{}
	attacher := &fakeAttacher{
		args: []string{"-t", "tmux attach-session -r -t pod-rig"},
	}
	l := &ViewerLauncher{
		Tmux:        attacher,
		TmuxSession: func(p *domain.Pod) string { return "pod-" + p.Name },
		SSHConfig: func(*domain.Pod) *domain.SSHConfig {
			return &domain.SSHConfig{Host: "10.0.0.2", User: "dev"}
		},
		Runner: runner,
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true),
		LaunchOptions{Viewer: ViewerOptions{Terminal: true}},
	)
	if err != nil {
		t.Fatalf("Launch --terminal: %v", err)
	}
	if runner.lastBin != "ssh" {
		t.Errorf("ran %q, want ssh", runner.lastBin)
	}
	joined := strings.Join(runner.lastArgs, " ")
	if !strings.Contains(joined, "attach-session -r") {
		t.Errorf("args %q must carry the read-only attach", joined)
	}
	if !strings.Contains(joined, "dev@10.0.0.2") {
		t.Errorf("args %q must target the pod's SSH endpoint", joined)
	}
	if attacher.gotSess != "pod-rig" {
		t.Errorf("session = %q, want pod-rig", attacher.gotSess)
	}
}

// The terminal view needs tmux over SSH and nothing else, so it works
// on a pod created without the capability (US-0122 scenario 3).
func TestViewerTerminalWorksWithoutCapability(t *testing.T) {
	runner := &fakeRunner{}
	l := &ViewerLauncher{
		Tmux: &fakeAttacher{
			args: []string{"-t", "tmux attach-session -r -t pod-plain"},
		},
		TmuxSession: func(p *domain.Pod) string { return "pod-" + p.Name },
		SSHConfig: func(*domain.Pod) *domain.SSHConfig {
			return &domain.SSHConfig{Host: "h", User: "u"}
		},
		Runner: runner,
	}

	if err := l.Launch(
		context.Background(), viewerPod("plain", false),
		LaunchOptions{Viewer: ViewerOptions{Terminal: true}},
	); err != nil {
		t.Fatalf("terminal view on a plain pod: %v", err)
	}
}

// A missing tmux session surfaces the attacher's own NOT_FOUND
// envelope naming `pod ssh`, not a new shell.
func TestViewerTerminalMissingSessionPropagatesEnvelope(t *testing.T) {
	runner := &fakeRunner{}
	l := &ViewerLauncher{
		Tmux: &fakeAttacher{err: &output.Error{
			Code:         output.CodeNotFound,
			Message:      `no tmux session "pod-rig" to view on h`,
			SuggestedFix: "run `pod ssh` to start a session, then retry",
			ExitCode:     3,
		}},
		TmuxSession: func(p *domain.Pod) string { return "pod-" + p.Name },
		SSHConfig: func(*domain.Pod) *domain.SSHConfig {
			return &domain.SSHConfig{Host: "h", User: "u"}
		},
		Runner: runner,
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true),
		LaunchOptions{Viewer: ViewerOptions{Terminal: true}},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.SuggestedFix, "pod ssh") {
		t.Errorf("fix %q must point at `pod ssh`", env.SuggestedFix)
	}
	if runner.lastBin != "" {
		t.Errorf("must not run ssh when there is no session, ran %q",
			runner.lastBin)
	}
}

// A connector with no SSH transport — the mock adapter's SSHConfig()
// is nil — must produce a clear error, never a nil dereference.
func TestViewerNonTunnelableConnectorErrors(t *testing.T) {
	runner := &fakeRunner{}
	l := &ViewerLauncher{
		Tmux:        &fakeAttacher{},
		TmuxSession: func(p *domain.Pod) string { return "pod-" + p.Name },
		SSHConfig:   func(*domain.Pod) *domain.SSHConfig { return nil },
		Runner:      runner,
	}

	err := l.Launch(
		context.Background(), viewerPod("mocky", true),
		LaunchOptions{Viewer: ViewerOptions{Terminal: true}},
	)
	env := asEnvelope(t, err)
	if env.Code != output.CodeGeneric || env.ExitCode != 1 {
		t.Fatalf("envelope = %+v, want GENERIC/1", env)
	}
	if !strings.Contains(env.Message, "mocky") {
		t.Errorf("message %q must echo the failing pod", env.Message)
	}
	if env.SuggestedFix == "" {
		t.Error("envelope lacks a suggested fix")
	}
	if runner.lastBin != "" {
		t.Errorf("must not run ssh without a transport, ran %q",
			runner.lastBin)
	}
}

// A failing opener is reported with a fix the user can act on, and
// never as a bare exec error.
func TestViewerOpenFailureIsCorrective(t *testing.T) {
	l := &ViewerLauncher{
		Sessions: &fakeSessions{
			sess: liveSession("rig-id", 6080), has: true,
		},
		Opener: &fakeOpener{err: errors.New("no handler")},
	}

	err := l.Launch(
		context.Background(), viewerPod("rig", true), LaunchOptions{},
	)
	env := asEnvelope(t, err)
	if env.ExitCode != 1 {
		t.Fatalf("envelope = %+v, want exit 1", env)
	}
	if !strings.Contains(env.SuggestedFix, "--no-open") {
		t.Errorf("fix %q must offer --no-open", env.SuggestedFix)
	}
}
