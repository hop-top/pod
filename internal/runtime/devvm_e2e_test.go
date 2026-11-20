//go:build devvm_e2e

package runtime_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
)

// Live check of the devvm runtime on a macOS or Linux host that has
// devvm and a VM already made for a project folder. Not part of the
// normal suite:
//
//	POD_E2E_DEVVM_DIR=/abs/project/folder \
//	  go test -tags devvm_e2e -run TestDevvmE2E -v ./internal/runtime/
//
// The pod host is the machine running the test. The session runs
// `sleep`, never a harness: nothing authenticates and no model is
// called.

type localHost struct{}

func (localHost) Exec(ctx context.Context, cmd string) (string, string, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "bash", "-c", cmd)
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	return out.String(), errb.String(), err
}

func (localHost) Upload(context.Context, string, string) error   { return fmt.Errorf("unused") }
func (localHost) Download(context.Context, string, string) error { return fmt.Errorf("unused") }
func (localHost) Forward(context.Context, int, int) (io.Closer, error) {
	return nil, fmt.Errorf("unused")
}
func (localHost) SSHConfig() *domain.SSHConfig { return nil }

func TestDevvmE2E(t *testing.T) {
	dir := os.Getenv("POD_E2E_DEVVM_DIR")
	if dir == "" {
		t.Skip("POD_E2E_DEVVM_DIR not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	conn := localHost{}
	rt := devvmRT(t)

	if ok, why := rt.Available(ctx, conn, &domain.Pod{}); !ok {
		t.Fatalf("devvm not available: %s", why)
	}
	spec := runtime.Spec{
		Pod: "probe", Tool: "claude", Binary: "sleep", Args: []string{"600"},
		Workdir: dir, Session: "pod-probe-claude",
	}
	sess, err := rt.Prepare(ctx, conn, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("attach: %s", sess.AttachCmd)
	t.Logf("view: %s", sess.ViewCmd)
	t.Cleanup(func() { _ = rt.Stop(context.Background(), conn, sess) })
	if sess.Reused {
		t.Fatal("fresh session must not be reused")
	}

	again, err := rt.Prepare(ctx, conn, spec)
	if err != nil || !again.Reused {
		t.Fatalf("second prepare: %+v %v", again, err)
	}

	// The session runs in the project folder, inside the VM.
	alias := attachAliasOf(t, sess.AttachCmd)
	hop := "ssh -o BatchMode=yes -F " +
		`"${XDG_DATA_HOME:-$HOME/.local/share}/devvm/ssh_config" ` + alias + " "
	out, _, err := conn.Exec(ctx, hop+runtime.Quote(
		"tmux display-message -p -t pod-probe-claude '#{pane_current_path} #{pane_current_command}'"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("pane: %s", strings.TrimSpace(out))
	if !strings.HasPrefix(strings.TrimSpace(out), dir+" sleep") {
		t.Fatalf("pane = %q, want %q running sleep", out, dir)
	}

	if err := rt.Stop(ctx, conn, sess); err != nil {
		t.Fatal(err)
	}
	has, _, _ := conn.Exec(ctx, hop+runtime.Quote(runtime.HostHasSessionCmd("pod-probe-claude")))
	if strings.TrimSpace(has) != "no" {
		t.Fatalf("session still there after Stop: %q", has)
	}
}

func attachAliasOf(t *testing.T, attach string) string {
	t.Helper()
	f := strings.Fields(attach)
	for i, w := range f {
		if w == "-F" && i+2 < len(f) {
			return f[i+2]
		}
	}
	t.Fatalf("no alias in %q", attach)
	return ""
}

// TestDevvmSupervisorE2E drives the devvm supervisor commands against
// a VM that already runs hsd (binary on the VM PATH, unit `hsd`).
// pod never installs hsd; install it in the VM first. The token is
// minted, fetched to a 0600 file and dropped; its value is never
// logged.
func TestDevvmSupervisorE2E(t *testing.T) {
	dir := os.Getenv("POD_E2E_DEVVM_DIR")
	if dir == "" || os.Getenv("POD_E2E_DEVVM_HSD") == "" {
		t.Skip("POD_E2E_DEVVM_DIR and POD_E2E_DEVVM_HSD not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	conn := localHost{}
	rt := devvmRT(t)
	sb, ok := rt.(runtime.SupervisorSandbox)
	if !ok {
		t.Fatal("devvm must host the supervisor")
	}
	tgt, err := sb.SupervisorUp(ctx, conn,
		runtime.SupervisorSpec{Pod: "probe", Workdir: dir}, dir)
	if err != nil {
		t.Fatal(err)
	}
	run := func(what, cmd string) string {
		t.Helper()
		out, stderr, err := conn.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s", what, err, stderr)
		}
		return out
	}
	run("ready", tgt.ReadyCmd)
	run("drop", tgt.DropCmd)
	run("mint", tgt.MintCmd)
	file := t.TempDir() + "/token"
	run("fetch", tgt.FetchCmd(file))
	st, err := os.Stat(file)
	if err != nil || st.Size() < 16 || st.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v %v", st, err)
	}
	run("drop", tgt.DropCmd)
	logs := run("logs", tgt.LogsCmd)
	if !strings.Contains(logs, "hsd") {
		t.Fatalf("logs = %q", logs)
	}
}
