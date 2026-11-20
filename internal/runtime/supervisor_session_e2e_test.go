//go:build supervisor_e2e

package runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/runtime"
)

// fakeClaude stands in for the claude binary in the test image: the
// supervisor's claude driver detects it (`--version`), speaks the
// stream-json control protocol with it (only `initialize` is answered,
// no `/context` command, so no model and no login is involved) and
// keeps it alive. It reports what it sees in its environment: the
// value as received (the supervisor masks it in the journal) and its
// length and sha256 (proof the exact value arrived).
const fakeClaude = `#!/usr/bin/env node
const {createHash} = require('crypto');
if (process.argv.includes('--version')) { console.log('2.1.328 (Claude Code)'); process.exit(0); }
const out = (o) => process.stdout.write(JSON.stringify(o) + '\n');
const v = process.env.CLAUDE_CODE_OAUTH_TOKEN;
out({type: 'assistant', fake: 'env', text: 'CLAUDE_CODE_OAUTH_TOKEN=' + (v === undefined ? '<unset>' : v)});
out({type: 'assistant', fake: 'sum', text: 'len=' + (v || '').length + ' sha256=' + createHash('sha256').update(v || '').digest('hex')});
require('readline').createInterface({input: process.stdin}).on('line', (l) => {
  let m; try { m = JSON.parse(l); } catch (e) { return; }
  if (m.type === 'control_request' && m.request && m.request.subtype === 'initialize') {
    out({type: 'control_response', response: {subtype: 'success', request_id: m.request_id,
      response: {commands: [], models: [], claude_code_version: '2.1.328'}}});
  }
}).on('close', () => process.exit(0));
setInterval(() => {}, 1 << 30);
`

// A session of the supervisor consumes a secret pod provisioned:
// ProvisionSecret writes it, SessionCredentials names it, the
// supervisor reads it at start and the (fake) harness sees it under
// its declared env name, while the value reaches no journal response,
// container log or pod-host file. Same host requirements as
// TestSupervisorE2E (POD_E2E_SSH, POD_E2E_HSD_SRC, optional
// POD_E2E_PATH). Only pod-sup-test-* objects are created, removed by
// exact name.
func TestSupervisorSessionConsumesSecretE2E(t *testing.T) {
	target, src := os.Getenv("POD_E2E_SSH"), os.Getenv("POD_E2E_HSD_SRC")
	if target == "" || src == "" {
		t.Skip("POD_E2E_SSH and POD_E2E_HSD_SRC not set")
	}
	h := sshHost{target: target, path: os.Getenv("POD_E2E_PATH")}
	if h.path == "" {
		h.path = "/usr/local/bin"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	const (
		image     = "pod-sup-test-sess-harness:1"
		volPrefix = "pod-sup-test-sess-"
		envName   = "CLAUDE_CODE_OAUTH_TOKEN"
		fake      = "pod-sup-test-FAKE-secret-value-0003"
	)
	dir, err := os.MkdirTemp("/tmp", "podsupsess")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	stateDir := filepath.Join(dir, "state")
	regPath := filepath.Join(dir, "hop", "registry.json")
	svc := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir: stateDir, RegistryPath: regPath,
		Note: func(f string, a ...any) { t.Logf(f, a...) },
	})
	rt := runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: image, HSDSrc: src, VolumePrefix: volPrefix,
	})
	srcDir := filepath.Join(dir, "src") // the operator's own source file; scanned separately
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secFile := filepath.Join(srcDir, "fake-secret")
	if err := os.WriteFile(secFile, []byte(fake+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := runtime.SupervisorSpec{Pod: "sup-test-sess", Secrets: []runtime.DeclaredSecret{{
		Harness: "claude", Env: envName,
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: secFile},
	}}}
	name := spec.Name() // pod-sup-test-sess-hsd
	secPath := runtime.SecretPath("claude", envName)

	sh := func(cmd string) string {
		t.Helper()
		out, stderr, err := h.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", cmd, err, out, stderr)
		}
		return strings.TrimSpace(out)
	}
	cleanup := func() {
		_, _, _ = h.Exec(ctx, "docker rm -f "+name+" "+name+"-prep")
		_, _, _ = h.Exec(ctx, "docker volume rm "+runtime.StateVolumePrefix+name)
		for _, tool := range []string{"claude", "codex", "opencode", "pi"} {
			_, _, _ = h.Exec(ctx, "docker volume rm "+volPrefix+tool)
		}
		_, _, _ = h.Exec(ctx, "docker rmi "+image)
	}
	cleanup()
	defer cleanup()

	// Test image: the harness image with the fake in place of claude.
	df := runtime.HarnessDockerfile() + "\nUSER root\n" +
		"RUN rm -f /usr/local/bin/claude && echo " +
		base64.StdEncoding.EncodeToString([]byte(fakeClaude)) +
		" | base64 -d > /usr/local/bin/claude && chmod 0755 /usr/local/bin/claude\nUSER pod\n"
	sh("printf %s " + runtime.Quote(df) + " | docker build --build-context hsd=" + runtime.Word(src) + " -t " + image + " -")

	info, err := svc.Start(ctx, rt, h, spec)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	ent, ok := mustReg(t, regPath).Get("hsd", "sup-test-sess/devcontainer")
	if !ok {
		t.Fatal("no registry entry")
	}
	defer func() { _ = svc.Stop(ctx, rt, h, spec) }()
	cl, err := runtime.NewSessionClient(info.Socket, ent.TokenRef)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	// the declared secret is provisioned: 600 0:0 in 700 0:0 dirs
	layout := "700 0:0 directory\n700 0:0 directory\n600 0:0 regular file"
	statCmd := "docker exec " + name + " stat -c '%a %u:%g %F' /var/lib/hsd/secrets /var/lib/hsd/secrets/claude " + secPath
	if got := sh(statCmd); got != layout {
		t.Fatalf("secret layout before the session:\n%s", got)
	}

	harnessProcs := func() string {
		return sh("docker exec " + name + " sh -c 'grep -l [c]laude /proc/[0-9]*/cmdline 2>/dev/null | wc -l'")
	}
	workspace := "/home/pod/work"

	// negative: credentials naming a secret that is not provisioned
	// are refused at start, and no harness process is left behind
	bad, err := cl.Create(ctx, runtime.SessionSpec{
		RequestID: "neg-1", Harness: "claude", Workspace: workspace,
		Credentials: []runtime.SessionCredential{{
			Env: "ANTHROPIC_API_KEY", File: runtime.SecretPath("claude", "ANTHROPIC_API_KEY")}},
	})
	if err != nil {
		t.Fatalf("Create (missing secret): %v", err)
	}
	_, err = cl.Start(ctx, bad.ID)
	var se *runtime.SessionError
	if !errors.As(err, &se) || se.Status != http.StatusUnprocessableEntity ||
		se.Code != "credentials_not_ready" || se.Reason != "credentials" {
		t.Fatalf("Start with a missing secret = %v, want 422 credentials_not_ready", err)
	}
	if !strings.Contains(se.Message, "ANTHROPIC_API_KEY") {
		t.Errorf("error does not name the variable: %q", se.Message)
	}
	if n := harnessProcs(); n != "0" {
		t.Errorf("harness processes after a refused start: %s", n)
	}
	badEv, err := cl.Events(ctx, bad.ID, 0, 256)
	if err != nil || !strings.Contains(string(badEv.Raw), "session_start_failed") {
		t.Errorf("refused start not journaled: %v", err)
	}

	// positive: the session declares exactly what pod's list says
	rec, err := cl.Create(ctx, runtime.SessionSpec{
		RequestID: "pos-1", Harness: "claude", Workspace: workspace,
		Credentials: runtime.SessionCredentials(spec.Secrets, "claude"),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	startCtx, startCancel := context.WithTimeout(ctx, 150*time.Second)
	run, err := cl.Start(startCtx, rec.ID)
	startCancel()
	if err != nil {
		var logs string
		logs, _, _ = h.Exec(ctx, "docker logs --tail 20 "+name+" 2>&1")
		t.Fatalf("Start: %v\ncontainer log tail:\n%s", err, logs)
	}
	if run.State != "running" || !run.Started || run.Generation != 1 {
		t.Fatalf("Start = %+v, want running, started, generation 1", run)
	}
	if n := harnessProcs(); n != "1" {
		t.Errorf("harness processes while running: %s, want 1", n)
	}

	// what the harness saw, from the journal: exact value (sha256) and
	// the masked line
	want := sha256.Sum256([]byte(fake))
	wantSum := "len=" + strconv.Itoa(len(fake)) + " sha256=" + hex.EncodeToString(want[:])
	var all string
	deadline := time.Now().Add(20 * time.Second)
	for {
		ev, err := cl.Events(ctx, rec.ID, 0, 256)
		if err != nil {
			t.Fatalf("Events: %v", err)
		}
		all = string(ev.Raw)
		if strings.Contains(all, wantSum) || time.Now().After(deadline) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !strings.Contains(all, wantSum) {
		t.Errorf("harness did not see the declared value under %s (no %q in the journal):\n%s", envName, wantSum, all)
	}
	if !strings.Contains(all, envName+"=[redacted]") {
		t.Errorf("harness output not in the journal in masked form:\n%s", all)
	}
	if strings.Contains(all, fake) {
		t.Error("raw secret value in the events response")
	}

	// the value is nowhere it should not be
	if out, _, _ := h.Exec(ctx, "docker logs "+name+" 2>&1"); strings.Contains(out, fake) {
		t.Error("secret value in the container log")
	}
	if out, _, _ := h.Exec(ctx, "docker inspect "+name); strings.Contains(out, fake) {
		t.Error("secret value in the container's inspect output")
	}
	// supervisor state outside the secrets directory (session record,
	// journal, blobs), read as root
	if out, _, _ := h.Exec(ctx, "docker exec -u 0:0 "+name+" grep -rlF "+runtime.Quote(fake)+" /var/lib/hsd --exclude-dir=secrets"); strings.TrimSpace(out) != "" {
		t.Errorf("secret value in supervisor state:\n%s", out)
	}
	if out, _, _ := h.Exec(ctx, "grep -rlF "+runtime.Quote(fake)+" $HOME/.pod/supervisor 2>/dev/null"); strings.TrimSpace(out) != "" {
		t.Errorf("secret value in a pod-host file:\n%s", out)
	}
	// local pod state: everything but the operator's own source file
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == secFile {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), fake) {
			t.Errorf("secret value in local pod file %s", p)
		}
		return nil
	})
	// the secret file is as pod left it
	if got := sh(statCmd); got != layout {
		t.Errorf("secret layout after the session:\n%s", got)
	}
	if got := sh("docker exec -u 0:0 " + name + " cat " + secPath); got != fake {
		t.Error("secret file content changed")
	}

	// stop: state stopped, harness process gone, start is repeatable
	stopped, err := cl.Stop(ctx, rec.ID)
	if err != nil || stopped.State != "stopped" || !stopped.Stopped {
		t.Fatalf("Stop = %+v, %v", stopped, err)
	}
	if n := harnessProcs(); n != "0" {
		t.Errorf("harness processes after stop: %s", n)
	}
	ev, err := cl.Events(ctx, rec.ID, 0, 256)
	if err != nil || strings.Contains(string(ev.Raw), fake) {
		t.Errorf("events after stop: %v (raw value present: %v)", err, strings.Contains(string(ev.Raw), fake))
	}
}
