package runtime_test

// The devvm CLI is not installed anywhere yet (release too young to
// vet), so every transcript below is HAND-WRITTEN from devvm's
// documented output (internal/msg ssh_host_info and docs/using/ssh),
// not recorded. Live verification is pending devvm vetting.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

const hostOut = "Connect with ssh devvm-website, or with Remote-SSH: " +
	"Connect to Host in VS Code or Cursor.\n" +
	"The project folder in the VM is /home/u/.pod/devvm/alpha.\n" +
	"POD_DIR=/home/u/.pod/devvm/alpha\n"

func devvmRT(t *testing.T) runtime.Runtime {
	t.Helper()
	rt, err := runtime.Default().Get("devvm")
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func rule(match, out string) runtimetest.Rule {
	return runtimetest.Rule{Match: match,
		Reply: runtimetest.Reply{Stdout: out}}
}

func failRule(match string) runtimetest.Rule {
	return runtimetest.Rule{Match: match,
		Reply: runtimetest.Reply{Err: errors.New("exit 1")}}
}

func devvmSpec() runtime.Spec {
	s := spec()
	s.Session = "pod-alpha-claude"
	return s
}

func TestDevvmSupportsStaticSet(t *testing.T) {
	f, ok := devvmRT(t).(runtime.ToolFilter)
	if !ok {
		t.Fatal("devvm must implement ToolFilter")
	}
	for _, tool := range []string{"claude", "codex", "opencode"} {
		if ok, _ := f.Supports(tool); !ok {
			t.Errorf("%s must be supported", tool)
		}
	}
	for _, tool := range []string{"pi", "aider", "cursor"} {
		if ok, why := f.Supports(tool); ok || why == "" {
			t.Errorf("%s must be unsupported with a reason", tool)
		}
	}
}

func TestDevvmAutoFallsThroughForPi(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("uname -s", "Darwin\n"),
	}}
	sel, err := runtime.Select(context.Background(),
		runtime.Default(), conn, &domain.Pod{}, "pi", "")
	if err != nil {
		t.Fatal(err)
	}
	if sel.Runtime.Name() == "devvm" {
		t.Fatal("pi must not select devvm")
	}
	if !strings.Contains(sel.Skipped["devvm"], "pi") {
		t.Fatalf("skipped = %v", sel.Skipped)
	}
	sel, err = runtime.Select(context.Background(),
		runtime.Default(), conn, &domain.Pod{}, "claude", "")
	if err != nil || sel.Runtime.Name() != "devvm" {
		t.Fatalf("claude on mac with devvm: sel=%v err=%v", sel, err)
	}
}

func TestDevvmAvailable(t *testing.T) {
	rt := devvmRT(t)
	ctx := context.Background()
	cases := []struct {
		name   string
		rules  []runtimetest.Rule
		ok     bool
		reason string
	}{
		{"darwin", []runtimetest.Rule{rule("uname -s", "Darwin\n")}, true, ""},
		{"linux with kvm", []runtimetest.Rule{rule("uname -s", "Linux\n")}, true, ""},
		{"linux without kvm", []runtimetest.Rule{
			rule("uname -s", "Linux\n"), failRule("/dev/kvm")}, false, "kvm"},
		{"no devvm", []runtimetest.Rule{failRule("command -v devvm")},
			false, "devvm not installed"},
		{"no ssh", []runtimetest.Rule{failRule("command -v ssh")},
			false, "ssh"},
		{"other os", []runtimetest.Rule{rule("uname -s", "FreeBSD\n")},
			false, "macOS and Linux"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, why := rt.Available(ctx,
				&runtimetest.Conn{Rules: tc.rules}, &domain.Pod{})
			if ok != tc.ok || !strings.Contains(why, tc.reason) {
				t.Fatalf("ok=%v reason=%q", ok, why)
			}
		})
	}
	if ok, why := rt.Available(ctx, nil, &domain.Pod{}); ok || why == "" {
		t.Fatalf("nil conn: ok=%v reason=%q", ok, why)
	}
}

func TestDevvmPrepareHopsThroughAlias(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("devvm host", hostOut),
		rule("command -v claude", "/usr/bin/claude\n"),
		rule("has-session", "no\n"),
	}}
	sess, err := devvmRT(t).Prepare(context.Background(), conn, devvmSpec())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Reused || sess.Runtime != "devvm" {
		t.Fatalf("sess = %+v", sess)
	}
	cfg := `-F "${XDG_DATA_HOME:-$HOME/.local/share}/devvm/ssh_config" devvm-website `
	if !strings.Contains(sess.AttachCmd, "ssh -t "+cfg) ||
		!strings.Contains(sess.AttachCmd, "tmux attach-session -t pod-alpha-claude") {
		t.Fatalf("AttachCmd = %s", sess.AttachCmd)
	}
	if !strings.Contains(sess.ViewCmd, cfg) ||
		!strings.Contains(sess.ViewCmd, "attach-session -r -t") {
		t.Fatalf("ViewCmd = %s", sess.ViewCmd)
	}
	calls := conn.Joined()
	// devvm host headless, from the project folder, never asks.
	if !strings.Contains(calls, "cd \"$d\"") ||
		!strings.Contains(calls, "devvm host --here --no-input </dev/null") {
		t.Fatalf("host call not headless:\n%s", calls)
	}
	// every VM-side call hops through the alias with -F.
	for _, c := range conn.Calls[1:] {
		if !strings.Contains(c, cfg) {
			t.Errorf("call without -F hop: %s", c)
		}
	}
	// tmux session started in the VM, in the VM project folder.
	if !strings.Contains(calls, "tmux new-session -d -s pod-alpha-claude") ||
		!strings.Contains(calls, "/home/u/.pod/devvm/alpha") {
		t.Fatalf("session not started in VM folder:\n%s", calls)
	}
	// pod's own ssh config is never touched.
	if strings.Contains(calls, ".ssh/config") ||
		strings.Contains(calls, "--ssh-config") {
		t.Fatalf("must not edit ~/.ssh/config:\n%s", calls)
	}
}

func TestDevvmPrepareReusesLiveSession(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("devvm host", hostOut),
		rule("command -v claude", "/usr/bin/claude\n"),
		rule("has-session", "yes\n"),
	}}
	sess, err := devvmRT(t).Prepare(context.Background(), conn, devvmSpec())
	if err != nil || !sess.Reused {
		t.Fatalf("sess=%+v err=%v", sess, err)
	}
	if strings.Contains(conn.Joined(), "new-session") {
		t.Fatal("live session must not restart")
	}
}

func TestDevvmPrepareFallbackAlias(t *testing.T) {
	s := devvmSpec()
	s.Workdir = "/srv/My Project_v2!!"
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("devvm host", "weird unparsable output\nPOD_DIR=/srv/My Project_v2!!\n"),
		rule("command -v claude", "/usr/bin/claude\n"),
		rule("has-session", "yes\n"),
	}}
	sess, err := devvmRT(t).Prepare(context.Background(), conn, s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sess.AttachCmd, " devvm-my-project-v2 ") {
		t.Fatalf("fallback alias wrong: %s", sess.AttachCmd)
	}
}

func TestDevvmPrepareBinaryMissing(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("devvm host", hostOut),
		failRule("command -v claude"),
	}}
	_, err := devvmRT(t).Prepare(context.Background(), conn, devvmSpec())
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 3 ||
		!strings.Contains(oe.SuggestedFix, "devvm setup --agents claude") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(conn.Joined(), "new-session") {
		t.Fatal("must not start a session without the binary")
	}
}

func TestDevvmPrepareHostFailure(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{failRule("devvm host")}}
	_, err := devvmRT(t).Prepare(context.Background(), conn, devvmSpec())
	var oe *output.Error
	if !errors.As(err, &oe) || !strings.Contains(oe.SuggestedFix, "`devvm` once") {
		t.Fatalf("err = %v", err)
	}
}

func TestDevvmStopKillsTmuxOnly(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		rule("devvm host", hostOut),
		rule("command -v claude", "/usr/bin/claude\n"),
		rule("has-session", "yes\n"),
	}}
	rt := devvmRT(t)
	sess, err := rt.Prepare(context.Background(), conn, devvmSpec())
	if err != nil {
		t.Fatal(err)
	}
	conn.Calls = nil
	if err := rt.Stop(context.Background(), conn, sess); err != nil {
		t.Fatal(err)
	}
	got := conn.Joined()
	if !strings.Contains(got, "devvm-website") ||
		!strings.Contains(got, "kill-session -t pod-alpha-claude") {
		t.Fatalf("stop = %s", got)
	}
	for _, bad := range []string{"devvm stop", "devvm rm", "devvm restart"} {
		if strings.Contains(got, bad) {
			t.Fatalf("Stop must leave the VM running: %s", got)
		}
	}
}

func TestDevvmStopGoneVMIsNoop(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{{
		Match: "kill-session",
		Reply: runtimetest.Reply{
			Stderr: "ssh: Could not resolve hostname devvm-website",
			Err:    errors.New("exit 255")},
	}}}
	sess := runtime.Session{Name: "pod-alpha-claude",
		AttachCmd: `ssh -t -F "x/ssh_config" devvm-website 'tmux attach-session -t pod-alpha-claude'`}
	if err := devvmRT(t).Stop(context.Background(), conn, sess); err != nil {
		t.Fatalf("stopped VM must be a no-op: %v", err)
	}
}
