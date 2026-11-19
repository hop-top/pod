package runtime_test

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

func hostRT(t *testing.T) runtime.Runtime {
	t.Helper()
	rt, err := runtime.Default().Get("host")
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func spec() runtime.Spec {
	return runtime.Spec{
		Pod:     "alpha",
		Tool:    "claude",
		Binary:  "claude",
		Args:    []string{"--resume"},
		Session: "pod-alpha-claude",
	}
}

func TestSessionName(t *testing.T) {
	cases := map[[2]string]string{
		{"alpha", "claude"}:   "pod-alpha-claude",
		{"my.pod x", "codex"}: "pod-my-pod-x-codex",
		{"a", "opencode"}:     "pod-a-opencode",
	}
	for in, want := range cases {
		if got := runtime.SessionName(in[0], in[1]); got != want {
			t.Errorf("SessionName(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestQuote(t *testing.T) {
	if got := runtime.Quote("it's"); got != `'it'\''s'` {
		t.Fatalf("Quote = %s", got)
	}
}

func TestHostAvailable(t *testing.T) {
	rt := hostRT(t)
	ok, _ := rt.Available(context.Background(),
		&runtimetest.Conn{}, &domain.Pod{})
	if !ok {
		t.Fatal("host with tmux must be available")
	}
	missing := &runtimetest.Conn{Rules: []runtimetest.Rule{{
		Match: "command -v tmux",
		Reply: runtimetest.Reply{Err: errors.New("exit 1")},
	}}}
	ok, reason := rt.Available(context.Background(),
		missing, &domain.Pod{})
	if ok || !strings.Contains(reason, "tmux") {
		t.Fatalf("ok=%v reason=%q", ok, reason)
	}
	ok, reason = rt.Available(context.Background(), nil, &domain.Pod{})
	if ok || reason == "" {
		t.Fatalf("nil conn: ok=%v reason=%q", ok, reason)
	}
}

func TestHostPrepareStartsDetachedTmux(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		{Match: "has-session", Reply: runtimetest.Reply{Stdout: "no\n"}},
		{Match: "command -v claude",
			Reply: runtimetest.Reply{Stdout: "/home/u/.local/bin/claude\n"}},
	}}
	sess, err := hostRT(t).Prepare(context.Background(), conn, spec())
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	all := conn.Joined()
	for _, want := range []string{
		"command -v claude",
		"tmux has-session -t pod-alpha-claude",
		"tmux new-session -d -s pod-alpha-claude",
		"claude --resume",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("commands missing %q:\n%s", want, all)
		}
	}
	if sess.Reused {
		t.Error("fresh session must not be Reused")
	}
	if sess.Name != "pod-alpha-claude" || sess.Runtime != "host" {
		t.Errorf("session = %+v", sess)
	}
	if sess.AttachCmd != "tmux attach-session -t pod-alpha-claude" {
		t.Errorf("AttachCmd = %q", sess.AttachCmd)
	}
	if sess.ViewCmd != "tmux attach-session -r -t pod-alpha-claude" {
		t.Errorf("ViewCmd = %q", sess.ViewCmd)
	}
}

func TestHostPrepareReusesLiveSession(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		{Match: "has-session", Reply: runtimetest.Reply{Stdout: "yes\n"}},
		{Match: "command -v claude",
			Reply: runtimetest.Reply{Stdout: "/bin/claude\n"}},
	}}
	sess, err := hostRT(t).Prepare(context.Background(), conn, spec())
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Reused {
		t.Error("live session must be Reused")
	}
	if strings.Contains(conn.Joined(), "new-session") {
		t.Errorf("reuse must not start a second session:\n%s", conn.Joined())
	}
}

func TestHostPrepareMissingBinary(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{{
		Match: "command -v claude",
		Reply: runtimetest.Reply{Err: errors.New("exit 1")},
	}}}
	_, err := hostRT(t).Prepare(context.Background(), conn, spec())
	var oe *output.Error
	if !errors.As(err, &oe) {
		t.Fatalf("want *output.Error, got %T %v", err, err)
	}
	if oe.ExitCode != 3 || oe.Code != output.CodeNotFound {
		t.Errorf("code=%s exit=%d, want NOT_FOUND/3", oe.Code, oe.ExitCode)
	}
	if !strings.Contains(oe.SuggestedFix, "log in") ||
		!strings.Contains(oe.Message, "claude") {
		t.Errorf("remediation missing: %+v", oe)
	}
	if strings.Contains(conn.Joined(), "new-session") {
		t.Error("must not start a session without the binary")
	}
	if strings.Contains(conn.Joined(), "install") {
		t.Error("no silent install")
	}
}

func TestHostPrepareEnvAndWorkdirQuoted(t *testing.T) {
	conn := &runtimetest.Conn{Rules: []runtimetest.Rule{
		{Match: "has-session", Reply: runtimetest.Reply{Stdout: "no"}},
		{Match: "command -v", Reply: runtimetest.Reply{Stdout: "/x"}},
	}}
	s := spec()
	s.Workdir = "/srv/my proj"
	s.Env = map[string]string{"FOO": "a b"}
	if _, err := hostRT(t).Prepare(context.Background(), conn, s); err != nil {
		t.Fatal(err)
	}
	all := conn.Joined()
	if !strings.Contains(all, "-c '/srv/my proj'") {
		t.Errorf("workdir not quoted:\n%s", all)
	}
	if !strings.Contains(all, "FOO=") {
		t.Errorf("env missing:\n%s", all)
	}
}

func TestHostPrepareRejectsBadSession(t *testing.T) {
	s := spec()
	s.Session = "bad name; rm -rf /"
	_, err := hostRT(t).Prepare(context.Background(), &runtimetest.Conn{}, s)
	if err == nil {
		t.Fatal("invalid session name must fail")
	}
}

func TestHostStop(t *testing.T) {
	conn := &runtimetest.Conn{}
	err := hostRT(t).Stop(context.Background(), conn,
		runtime.Session{Runtime: "host", Name: "pod-alpha-claude"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(conn.Joined(), "tmux kill-session -t pod-alpha-claude") {
		t.Errorf("stop cmd: %s", conn.Joined())
	}
}
