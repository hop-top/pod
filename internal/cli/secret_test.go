package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

const cliSecret = "sk-ant-oat01-CLITESTSECRET-987654"

type secretEnv struct {
	app  *cli.App
	conn *runtimetest.Conn
	dir  string
	hits int
}

func newSecretEnv(t *testing.T, probe string) *secretEnv {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := &secretEnv{dir: t.TempDir()}
	e.conn = &runtimetest.Conn{Rules: []runtimetest.Rule{
		{Match: "echo link", Reply: runtimetest.Reply{Stdout: probe + "\n"}},
		{Match: "stat -c", Reply: runtimetest.Reply{Stdout: "700 0:0 directory\n700 0:0 directory\n600 0:0 regular file\n"}},
	}}
	e.app = testApp(t)
	e.app.Secrets = &runtime.SecretStore{Dir: filepath.Join(e.dir, "secrets")}
	e.app.SecretHost = func(_ context.Context, pod, rt string) (runtime.Runtime, domain.Connector, runtime.SupervisorSpec, error) {
		e.hits++
		r, err := runtime.Default().Get(rt)
		return r, e.conn, runtime.SupervisorSpec{Pod: pod}, err
	}
	return e
}

func (e *secretEnv) file(t *testing.T, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(e.dir, "tok")
	if err := os.WriteFile(p, []byte(cliSecret+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(p, mode)
	return p
}

func exitCode(err error) int {
	var oe *output.Error
	if e, ok := err.(interface{ AsCLIError() *output.Error }); ok {
		oe = e.AsCLIError()
	} else if x, ok := err.(*output.Error); ok {
		oe = x
	}
	if oe != nil {
		return oe.ExitCode
	}
	return 1
}

func TestSecretSetFromFileStreamsAndRecords(t *testing.T) {
	e := newSecretEnv(t, "absent")
	out, err := run(t, e.app, "secret", "set", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN",
		"--from-file", e.file(t, 0o600), "--format", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(e.conn.Stdins) != 1 || e.conn.Stdins[0] != cliSecret+"\n" {
		t.Fatalf("stdin = %q", e.conn.Stdins)
	}
	if strings.Contains(out, cliSecret) || strings.Contains(e.conn.Joined(), cliSecret) {
		t.Errorf("value leaked:\n%s\n%s", out, e.conn.Joined())
	}
	var res struct {
		Wrote bool
		File  string
	}
	_ = json.Unmarshal([]byte(out), &res)
	if !strings.Contains(out, "/var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("output lacks the sandbox path: %s", out)
	}
	// the store never holds the value
	b, _ := os.ReadFile(filepath.Join(e.dir, "secrets", "alpha.json"))
	if strings.Contains(string(b), cliSecret) || !strings.Contains(string(b), "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("store = %s", b)
	}
}

func TestSecretListNamesOnly(t *testing.T) {
	e := newSecretEnv(t, "absent")
	if _, err := run(t, e.app, "secret", "set", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN",
		"--from-file", e.file(t, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"secret", "list"}, {"secret", "list", "alpha", "--format", "json"}} {
		out, err := run(t, e.app, args...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, cliSecret) || !strings.Contains(out, "CLAUDE_CODE_OAUTH_TOKEN") {
			t.Errorf("%v: %s", args, out)
		}
	}
	// empty -> empty array under json
	e2 := newSecretEnv(t, "absent")
	out, err := run(t, e2.app, "secret", "list", "--format", "json")
	if err != nil || strings.TrimSpace(out) != "[]" {
		t.Errorf("empty list = %q %v", out, err)
	}
}

func TestSecretSetDryRunTouchesNothing(t *testing.T) {
	e := newSecretEnv(t, "absent")
	out, err := run(t, e.app, "secret", "set", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN",
		"--from-aps", "ci/CLAUDE_CODE_OAUTH_TOKEN", "--dry-run")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if e.hits != 0 || len(e.conn.Calls) != 0 {
		t.Errorf("dry-run reached the sandbox: hits=%d calls=%v", e.hits, e.conn.Calls)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "secrets")); err == nil {
		t.Error("dry-run wrote the store")
	}
	if !strings.Contains(out, "/var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("plan lacks the path:\n%s", out)
	}
}

func TestSecretSetRefusals(t *testing.T) {
	home := t.TempDir()
	cases := map[string][]string{
		"undeclared env":   {"secret", "set", "a", "claude", "OPENAI_API_KEY", "--from-aps", "p/OPENAI_API_KEY"},
		"unknown harness":  {"secret", "set", "a", "nope", "ANTHROPIC_API_KEY", "--from-aps", "p/ANTHROPIC_API_KEY"},
		"no source":        {"secret", "set", "a", "claude", "CLAUDE_CODE_OAUTH_TOKEN"},
		"two sources":      {"secret", "set", "a", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--from-aps", "p/CLAUDE_CODE_OAUTH_TOKEN", "--from-file", "/x"},
		"relative file":    {"secret", "set", "a", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--from-file", "rel"},
		"codex auth.json":  {"secret", "set", "a", "codex", "OPENAI_API_KEY", "--from-file", filepath.Join(home, ".codex", "auth.json")},
		"claude creds":     {"secret", "set", "a", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--from-file", filepath.Join(home, ".claude", ".credentials.json")},
		"bad aps ref":      {"secret", "set", "a", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--from-aps", "no-key"},
		"hsd reserved env": {"secret", "set", "a", "claude", "HSD_TOKEN", "--from-aps", "p/HSD_TOKEN"},
	}
	for name, args := range cases {
		e := newSecretEnv(t, "absent")
		t.Setenv("HOME", home)
		out, err := run(t, e.app, args...)
		if err == nil {
			t.Errorf("%s: accepted\n%s", name, out)
			continue
		}
		if exitCode(err) != 2 {
			t.Errorf("%s: exit %d, want 2 (%v)", name, exitCode(err), err)
		}
		if e.hits != 0 || len(e.conn.Calls) != 0 {
			t.Errorf("%s: sandbox touched", name)
		}
	}
	// the refusal carries the documented reason
	e := newSecretEnv(t, "absent")
	t.Setenv("HOME", home)
	_, err := run(t, e.app, cases["codex auth.json"]...)
	if err == nil || !strings.Contains(err.Error(), "refresh") {
		t.Errorf("refusal lacks reason: %v", err)
	}
}

func TestSecretSetRefusesLooseFile(t *testing.T) {
	e := newSecretEnv(t, "absent")
	_, err := run(t, e.app, "secret", "set", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN",
		"--from-file", e.file(t, 0o644))
	if err == nil {
		t.Fatal("0644 file accepted")
	}
	if len(e.conn.Stdins) != 0 {
		t.Error("wrote")
	}
}

func TestSecretRmRemovesBoth(t *testing.T) {
	e := newSecretEnv(t, "absent")
	if _, err := run(t, e.app, "secret", "set", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN",
		"--from-file", e.file(t, 0o600)); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runWrapped(t, e.app, "secret", "rm", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--confirm", "yes")
	out += errOut
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(e.conn.Joined(), "rm -f /var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("sandbox file kept:\n%s", e.conn.Joined())
	}
	if out, _ := run(t, e.app, "secret", "list", "--format", "json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("declaration kept: %s", out)
	}
}

func TestSecretRmNeedsConfirmationOffTTY(t *testing.T) {
	e := newSecretEnv(t, "absent")
	_, _, err := runWrapped(t, e.app, "secret", "rm", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN")
	if err == nil {
		t.Fatal("destructive rm ran without confirmation")
	}
	if len(e.conn.Calls) != 0 {
		t.Errorf("sandbox touched: %v", e.conn.Calls)
	}
}

func TestSecretRmDryRun(t *testing.T) {
	e := newSecretEnv(t, "absent")
	if _, err := run(t, e.app, "secret", "rm", "alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if len(e.conn.Calls) != 0 {
		t.Errorf("dry-run touched the sandbox")
	}
}

func TestSecretCapabilitiesLeaves(t *testing.T) {
	app := testApp(t)
	var buf bytes.Buffer
	app.Root.Cmd.SetOut(&buf)
	app.Root.Cmd.SetArgs([]string{"capabilities", "--format", "json"})
	if err := app.Root.Cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pod secret set", "pod secret list", "pod secret rm"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("capabilities lacks %q", want)
		}
	}
}
