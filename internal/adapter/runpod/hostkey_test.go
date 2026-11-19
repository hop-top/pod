package runpod

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

func pinDir(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	return filepath.Join(state, "pod", "ssh", "known_hosts")
}

func wantPinnedArgs(t *testing.T, who string, args []string, file, alias string) {
	t.Helper()
	got := " " + strings.Join(args, " ") + " "
	for _, w := range []string{
		" StrictHostKeyChecking=accept-new ",
		" UserKnownHostsFile=" + file + " ",
		" HostKeyAlias=" + alias + " ",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q: %s", who, w, got)
		}
	}
	for _, bad := range []string{"StrictHostKeyChecking=no", "/dev/null"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s carries lax option %q: %s", who, bad, got)
		}
	}
}

func TestConnectorPinsHostKeyOnEveryTransport(t *testing.T) {
	dir := pinDir(t)
	file := filepath.Join(dir, "runpod-p1")
	fr := &fakeRunner{}
	c := &runpodConnector{podID: "p1", direct: direct(), run: fr}
	ctx := context.Background()

	if _, _, err := c.Exec(ctx, "true"); err != nil {
		t.Fatal(err)
	}
	if err := c.Upload(ctx, "/l", "/r"); err != nil {
		t.Fatal(err)
	}
	if err := c.Download(ctx, "/r", "/l"); err != nil {
		t.Fatal(err)
	}
	for i, who := range []string{"exec", "upload", "download"} {
		wantPinnedArgs(t, who, fr.calls[i], file, "runpod-p1")
	}

	var fwd []string
	c.startForward = func(_ context.Context, a []string) (io.Closer, error) {
		fwd = a
		return io.NopCloser(nil), nil
	}
	if _, err := c.Forward(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	wantPinnedArgs(t, "forward", fwd, file, "runpod-p1")

	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pin file: %v %v", fi, err)
	}
}

func TestSSHConfigPinsDirectAndProxyApart(t *testing.T) {
	file := filepath.Join(pinDir(t), "runpod-p1")
	c := &runpodConnector{podID: "p1", direct: direct(), proxy: proxy()}
	cfg := c.SSHConfig()
	if cfg.KnownHostsFile != file || cfg.HostKeyPolicy != "accept-new" ||
		cfg.HostKeyAlias != "runpod-p1" {
		t.Errorf("direct cfg = %+v", cfg)
	}
	// Proxy gateway and pod sshd have different keys: one alias
	// each, so neither evicts the other.
	c.direct = nil
	cfg = c.SSHConfig()
	if cfg.KnownHostsFile != file || cfg.HostKeyAlias != "runpod-p1-proxy" {
		t.Errorf("proxy cfg = %+v", cfg)
	}
}

func TestExecHostKeyMismatchNamesPinFile(t *testing.T) {
	file := filepath.Join(pinDir(t), "runpod-p1")
	fr := &fakeRunner{
		stderr: "@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@",
		err:    errors.New("exit status 255"),
	}
	c := &runpodConnector{podID: "p1", direct: direct(), run: fr}
	_, _, err := c.Exec(context.Background(), "true")
	if err == nil || !strings.Contains(err.Error(), file) {
		t.Fatalf("err = %v, want it to name %s", err, file)
	}
	fr.stderr = "Permission denied"
	if err := c.Upload(context.Background(), "/l", "/r"); err == nil ||
		strings.Contains(err.Error(), "delete ") {
		t.Errorf("unrelated failure got pin advice: %v", err)
	}
}

func seedPin(t *testing.T, file string) {
	t.Helper()
	if err := os.WriteFile(file, []byte("runpod-p1 ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDestroyForgetsPinOnlyAfterTerminate(t *testing.T) {
	file := filepath.Join(pinDir(t), "runpod-p1")
	connect := func() { // creates the pin file
		c := &runpodConnector{podID: "p1", direct: direct(), run: &fakeRunner{}}
		_, _, _ = c.Exec(context.Background(), "true")
	}
	connect()
	seedPin(t, file)

	fc := &fakeClient{terminateErr: &APIError{StatusCode: http.StatusForbidden}}
	a := newTestAdapter(t, fc)
	if err := a.Destroy(context.Background(), "p1", poddomain.DestroyOpts{}); err == nil {
		t.Fatal("want error")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("pin dropped after FAILED destroy: %v", err)
	}

	fc.terminateErr = nil
	if err := a.Destroy(context.Background(), "p1", poddomain.DestroyOpts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("pin survives destroy: %v", err)
	}

	connect()
	seedPin(t, file)
	fc.terminateErr = &APIError{StatusCode: http.StatusNotFound}
	if err := a.Destroy(context.Background(), "p1", poddomain.DestroyOpts{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("pin survives destroy of already-gone pod: %v", err)
	}
}

// Stop wipes the container disk, so the resumed pod generates a
// new sshd key; a user-initiated stop must not leave a pin that
// refuses the resumed pod.
func TestStopForgetsPin(t *testing.T) {
	file := filepath.Join(pinDir(t), "runpod-p1")
	c := &runpodConnector{podID: "p1", direct: direct(), run: &fakeRunner{}}
	_, _, _ = c.Exec(context.Background(), "true")
	seedPin(t, file)

	fc := &fakeClient{actionPod: &Pod{ID: "p1", Status: StatusExited}}
	a := newTestAdapter(t, fc)
	if err := a.Stop(context.Background(), "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("pin survives stop: %v", err)
	}
}
