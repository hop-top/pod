package runtime_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

const testImage = "pod-harness:test"

var errExit = errors.New("exit status 1")

func dcRT(allowBuild bool) runtime.Runtime {
	return runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: testImage, AllowBuild: allowBuild, HSDSrc: "/opt/hsd",
	})
}

func dcSpec() runtime.Spec {
	return runtime.Spec{
		Pod:     "alpha",
		Tool:    "claude",
		Binary:  "claude",
		Args:    []string{"--resume"},
		Session: "pod-alpha-claude",
		Workdir: "/srv/proj",
	}
}

// dcConn scripts a healthy docker host. Tests override by listing
// extra rules first (first match wins).
func dcConn(extra ...runtimetest.Rule) *runtimetest.Conn {
	rules := append([]runtimetest.Rule{}, extra...)
	rules = append(rules,
		runtimetest.Rule{Match: "docker info", Reply: runtimetest.Reply{Stdout: "29.8.2\n"}},
		runtimetest.Rule{Match: "docker image inspect", Reply: runtimetest.Reply{Stdout: "sha256:abc\n"}},
		runtimetest.Rule{Match: "docker inspect", Reply: runtimetest.Reply{Err: errExit}},
		runtimetest.Rule{Match: "command -v", Reply: runtimetest.Reply{Stdout: "/usr/local/bin/claude\n"}},
		runtimetest.Rule{Match: "has-session", Reply: runtimetest.Reply{Stdout: "no\n"}},
	)
	return &runtimetest.Conn{Rules: rules}
}

func TestDevcontainerRegistered(t *testing.T) {
	rt, err := runtime.Default().Get("devcontainer")
	if err != nil {
		t.Fatal(err)
	}
	if rt.Name() != runtime.DevcontainerName {
		t.Fatalf("name = %q", rt.Name())
	}
}

func TestDevcontainerAvailable(t *testing.T) {
	ctx, pod := context.Background(), &domain.Pod{}

	ok, why := dcRT(false).Available(ctx, dcConn(), pod)
	if !ok || !strings.Contains(why, "present") {
		t.Fatalf("present image: ok=%v why=%q", ok, why)
	}

	ok, why = dcRT(false).Available(ctx, nil, pod)
	if ok || why == "" {
		t.Fatalf("nil conn: ok=%v why=%q", ok, why)
	}

	noDocker := dcConn(runtimetest.Rule{
		Match: "docker info", Reply: runtimetest.Reply{Err: errExit}})
	ok, why = dcRT(true).Available(ctx, noDocker, pod)
	if ok || !strings.Contains(why, "docker") {
		t.Fatalf("no docker: ok=%v why=%q", ok, why)
	}

	noImage := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	ok, why = dcRT(false).Available(ctx, noImage, pod)
	if ok || !strings.Contains(why, testImage) {
		t.Fatalf("missing image, build off: ok=%v why=%q", ok, why)
	}
	ok, why = dcRT(true).Available(ctx, noImage, pod)
	if !ok || !strings.Contains(why, "build") {
		t.Fatalf("missing image, build on: ok=%v why=%q", ok, why)
	}
}

func TestDevcontainerAvailableReadOnly(t *testing.T) {
	c := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	dcRT(true).Available(context.Background(), c, &domain.Pod{})
	for _, call := range c.Calls {
		if strings.Contains(call, "docker build") ||
			strings.Contains(call, "docker run") {
			t.Fatalf("Available mutated the host: %s", call)
		}
	}
}

func TestDevcontainerPrepareNew(t *testing.T) {
	c := dcConn()
	sess, err := dcRT(false).Prepare(context.Background(), c, dcSpec())
	if err != nil {
		t.Fatal(err)
	}
	if sess.Reused || sess.Runtime != "devcontainer" ||
		sess.Name != "pod-alpha-claude" {
		t.Fatalf("session = %+v", sess)
	}
	all := c.Joined()
	for _, want := range []string{
		"docker run -d",
		"--name pod-alpha-claude",
		"-v pod-harness-claude:/home/pod/.claude",
		"-v /srv/proj:/srv/proj",
		"-w /srv/proj",
		testImage + " sleep infinity",
		"docker exec pod-alpha-claude tmux new-session -d -s pod-alpha-claude",
		"-c /srv/proj",
		"claude --resume",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if sess.AttachCmd !=
		"docker exec -it pod-alpha-claude tmux attach-session -t pod-alpha-claude" {
		t.Errorf("attach = %s", sess.AttachCmd)
	}
	if sess.ViewCmd !=
		"docker exec -it pod-alpha-claude tmux attach-session -r -t pod-alpha-claude" {
		t.Errorf("view = %s", sess.ViewCmd)
	}
	if strings.Contains(sess.AttachCmd, " -r ") {
		t.Errorf("attach must be interactive: %s", sess.AttachCmd)
	}
}

func TestDevcontainerViewIsReadOnly(t *testing.T) {
	sess, err := dcRT(false).Prepare(
		context.Background(), dcConn(), dcSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sess.ViewCmd, "attach-session -r ") {
		t.Fatalf("ViewCmd not read-only: %s", sess.ViewCmd)
	}
}

func TestDevcontainerReuseLiveSession(t *testing.T) {
	c := dcConn(
		runtimetest.Rule{Match: "docker inspect",
			Reply: runtimetest.Reply{Stdout: "true\n"}},
		runtimetest.Rule{Match: "has-session",
			Reply: runtimetest.Reply{Stdout: "yes\n"}},
	)
	sess, err := dcRT(false).Prepare(context.Background(), c, dcSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !sess.Reused {
		t.Fatal("live session must be Reused")
	}
	all := c.Joined()
	for _, bad := range []string{"docker run", "docker start", "new-session"} {
		if strings.Contains(all, bad) {
			t.Errorf("reuse must not run %q:\n%s", bad, all)
		}
	}
}

func TestDevcontainerStartsStoppedContainer(t *testing.T) {
	c := dcConn(runtimetest.Rule{Match: "docker inspect",
		Reply: runtimetest.Reply{Stdout: "false\n"}})
	if _, err := dcRT(false).Prepare(context.Background(), c, dcSpec()); err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	if !strings.Contains(all, "docker start pod-alpha-claude") {
		t.Errorf("stopped container not started:\n%s", all)
	}
	if strings.Contains(all, "docker run") {
		t.Errorf("must not create a second container:\n%s", all)
	}
	if !strings.Contains(all, "new-session") {
		t.Errorf("session not started:\n%s", all)
	}
}

func TestDevcontainerMissingImageNoBuild(t *testing.T) {
	c := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	_, err := dcRT(false).Prepare(context.Background(), c, dcSpec())
	var oe *output.Error
	if !errors.As(err, &oe) {
		t.Fatalf("want *output.Error, got %v", err)
	}
	if oe.ExitCode != 3 || !strings.Contains(oe.SuggestedFix, "POD_DEVCONTAINER_BUILD") {
		t.Errorf("envelope = %+v", oe)
	}
	if strings.Contains(c.Joined(), "docker build") ||
		strings.Contains(c.Joined(), "docker run") {
		t.Errorf("must not build or run:\n%s", c.Joined())
	}
}

func TestDevcontainerBuildsWhenAllowed(t *testing.T) {
	c := dcConn(runtimetest.Rule{
		Match: "docker image inspect", Reply: runtimetest.Reply{Err: errExit}})
	if _, err := dcRT(true).Prepare(context.Background(), c, dcSpec()); err != nil {
		t.Fatal(err)
	}
	var build string
	for _, call := range c.Calls {
		if strings.Contains(call, "docker build") {
			build = call
		}
	}
	if build == "" {
		t.Fatalf("no build:\n%s", c.Joined())
	}
	if !strings.Contains(build, "-t "+testImage+" -") ||
		!strings.Contains(build, "FROM node:") ||
		!strings.Contains(build, "@anthropic-ai/claude-code@") {
		t.Errorf("build must pipe the embedded Dockerfile: %.200s", build)
	}
	if strings.Index(c.Joined(), "docker build") >
		strings.Index(c.Joined(), "docker run") {
		t.Error("build must precede run")
	}
}

func TestDevcontainerBuildFailure(t *testing.T) {
	c := dcConn(
		runtimetest.Rule{Match: "docker build",
			Reply: runtimetest.Reply{Stderr: "boom", Err: errExit}},
		runtimetest.Rule{Match: "docker image inspect",
			Reply: runtimetest.Reply{Err: errExit}},
	)
	_, err := dcRT(true).Prepare(context.Background(), c, dcSpec())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want build error with stderr, got %v", err)
	}
}

func TestDevcontainerUnsupportedHarness(t *testing.T) {
	c := dcConn()
	s := dcSpec()
	s.Tool, s.Binary = "aider", "aider"
	_, err := dcRT(true).Prepare(context.Background(), c, s)
	if err == nil || !strings.Contains(err.Error(), "aider") {
		t.Fatalf("want unsupported error, got %v", err)
	}
	if len(c.Calls) != 0 {
		t.Errorf("must fail before touching docker: %v", c.Calls)
	}
}

func TestDevcontainerSupportedHarnesses(t *testing.T) {
	for tool, vol := range map[string]string{
		"claude":   "-v pod-harness-claude:/home/pod/.claude",
		"codex":    "-v pod-harness-codex:/home/pod/.codex",
		"opencode": "-v pod-harness-opencode:/home/pod/.local/share/opencode",
		"pi":       "-v pod-harness-pi:/home/pod/.pi",
	} {
		c := dcConn()
		s := dcSpec()
		s.Tool, s.Binary = tool, tool
		s.Session = "pod-alpha-" + tool
		if _, err := dcRT(false).Prepare(context.Background(), c, s); err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		if !strings.Contains(c.Joined(), vol) {
			t.Errorf("%s: missing %q in:\n%s", tool, vol, c.Joined())
		}
	}
}

func TestDevcontainerBinaryMissing(t *testing.T) {
	c := dcConn(runtimetest.Rule{Match: "command -v",
		Reply: runtimetest.Reply{Err: errExit}})
	_, err := dcRT(false).Prepare(context.Background(), c, dcSpec())
	var oe *output.Error
	if !errors.As(err, &oe) || oe.ExitCode != 3 ||
		!strings.Contains(oe.Message, "devcontainer") {
		t.Fatalf("want binary-missing envelope, got %v", err)
	}
	if strings.Contains(c.Joined(), "new-session") {
		t.Error("must not start a session without the binary")
	}
}

func TestDevcontainerDockerDown(t *testing.T) {
	c := dcConn(runtimetest.Rule{Match: "docker info",
		Reply: runtimetest.Reply{Err: errExit}})
	_, err := dcRT(false).Prepare(context.Background(), c, dcSpec())
	if err == nil || !strings.Contains(err.Error(), "docker") {
		t.Fatalf("want docker error, got %v", err)
	}
}

func TestDevcontainerQuoting(t *testing.T) {
	c := dcConn()
	s := dcSpec()
	s.Args = []string{"--msg", "it's a test; rm -rf /"}
	s.Env = map[string]string{"B": "two words", "A": "1"}
	if _, err := dcRT(false).Prepare(context.Background(), c, s); err != nil {
		t.Fatal(err)
	}
	var ns string
	for _, call := range c.Calls {
		if strings.Contains(call, "new-session") {
			ns = call
		}
	}
	// Unwrap the three shell layers with a real sh: pod host shell,
	// tmux's sh -c, then bash -lc.
	rest := strings.TrimPrefix(ns,
		"docker exec pod-alpha-claude tmux new-session -d -s pod-alpha-claude -c /srv/proj ")
	layer := func(in string) string {
		out, err := exec.Command("sh", "-c", "printf %s "+in).Output()
		if err != nil {
			t.Fatalf("sh %q: %v", in, err)
		}
		return string(out)
	}
	tmuxArg := layer(rest)
	if !strings.HasPrefix(tmuxArg, "bash -lc ") {
		t.Fatalf("tmux arg = %q", tmuxArg)
	}
	inner := layer(strings.TrimPrefix(tmuxArg, "bash -lc "))
	words, err := exec.Command("sh", "-c",
		"set -- "+inner+`; for a in "$@"; do printf '[%s]' "$a"; done`).Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "[env][A=1][B=two words][claude][--msg][it's a test; rm -rf /]"
	if string(words) != want {
		t.Errorf("argv = %s, want %s", words, want)
	}
}

func TestDevcontainerRejectsBadInput(t *testing.T) {
	for name, mut := range map[string]func(*runtime.Spec){
		"session":  func(s *runtime.Spec) { s.Session = "a b;c" },
		"workdir":  func(s *runtime.Spec) { s.Workdir = "relative/dir" },
		"workdir2": func(s *runtime.Spec) { s.Workdir = "/a:/b" },
	} {
		c := dcConn()
		s := dcSpec()
		mut(&s)
		if _, err := dcRT(false).Prepare(context.Background(), c, s); err == nil {
			t.Errorf("%s: want error", name)
		}
		if len(c.Calls) != 0 {
			t.Errorf("%s: touched docker: %v", name, c.Calls)
		}
	}
}

func TestDevcontainerNoWorkdirNoBind(t *testing.T) {
	c := dcConn()
	s := dcSpec()
	s.Workdir = ""
	if _, err := dcRT(false).Prepare(context.Background(), c, s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.Joined(), "-v /") {
		t.Errorf("no workdir means no bind mount:\n%s", c.Joined())
	}
}

func TestDevcontainerStop(t *testing.T) {
	c := dcConn()
	rt := dcRT(false)
	if err := rt.Stop(context.Background(), c,
		runtime.Session{Name: "pod-alpha-claude"}); err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	if !strings.Contains(all,
		"docker exec pod-alpha-claude tmux kill-session -t pod-alpha-claude") ||
		!strings.Contains(all, "|| true") {
		t.Errorf("stop cmd = %s", all)
	}
	for _, bad := range []string{"docker rm", "docker stop", "docker kill"} {
		if strings.Contains(all, bad) {
			t.Errorf("Stop must leave the container: %s", all)
		}
	}
	if err := rt.Stop(context.Background(), c,
		runtime.Session{Name: "x y"}); err == nil {
		t.Error("invalid session must error")
	}
}

// echoConn mimics a transport with no docker behind it: every
// command "succeeds" with non-empty output.
type echoConn struct{ runtimetest.Conn }

func (*echoConn) Exec(_ context.Context, cmd string) (string, string, error) {
	return "mock-stdout: " + cmd, "", nil
}

func TestDevcontainerNotFooledByEchoTransport(t *testing.T) {
	ok, why := dcRT(true).Available(
		context.Background(), &echoConn{}, &domain.Pod{})
	if ok || !strings.Contains(why, "docker") {
		t.Fatalf("echo transport: ok=%v why=%q", ok, why)
	}
}
