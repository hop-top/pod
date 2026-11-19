package runloop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

func pinFile(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	return filepath.Join(state, "pod", "ssh", "known_hosts", "runloop-dbx_1")
}

func TestMaterializedSSHPinsHostKey(t *testing.T) {
	file := pinFile(t)
	keyDir := t.TempDir()
	a, err := New(&fakeClient{}, WithSSHKeyDir(keyDir))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := a.Connect(t.Context(), "dbx_1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.SSHConfig()
	if cfg == nil {
		t.Fatal("no SSHConfig")
	}
	if cfg.KnownHostsFile != file || cfg.HostKeyPolicy != "accept-new" ||
		cfg.HostKeyAlias != "runloop-dbx_1" {
		t.Errorf("cfg = %+v", cfg)
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pin file: %v %v", fi, err)
	}

	conf, err := os.ReadFile(filepath.Join(keyDir, "dbx_1.conf"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"StrictHostKeyChecking accept-new",
		"UserKnownHostsFile " + file,
		"HostKeyAlias runloop-dbx_1",
	} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("conf missing %q:\n%s", want, conf)
		}
	}
	for _, bad := range []string{"StrictHostKeyChecking no", "/dev/null"} {
		if strings.Contains(string(conf), bad) {
			t.Errorf("conf carries lax %q:\n%s", bad, conf)
		}
	}
}

func TestMaterializedSSHQuotesPinPathWithSpaces(t *testing.T) {
	state := filepath.Join(t.TempDir(), "with space")
	t.Setenv("XDG_STATE_HOME", state)
	keyDir := t.TempDir()
	a, _ := New(&fakeClient{}, WithSSHKeyDir(keyDir))
	if _, err := a.Connect(t.Context(), "dbx_1"); err != nil {
		t.Fatal(err)
	}
	conf, _ := os.ReadFile(filepath.Join(keyDir, "dbx_1.conf"))
	want := `UserKnownHostsFile "` + filepath.Join(state, "pod", "ssh", "known_hosts", "runloop-dbx_1") + `"`
	if !strings.Contains(string(conf), want) {
		t.Errorf("conf lacks %q:\n%s", want, conf)
	}
}

func TestDestroyForgetsPinOnlyAfterShutdown(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantErr bool
		gone    bool
	}{
		{"shutdown", nil, false, true},
		{"already terminal", &APIError{StatusCode: http.StatusConflict}, false, true},
		{"api error", &APIError{StatusCode: http.StatusInternalServerError}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := pinFile(t)
			f := &fakeClient{shutdownErr: tc.err}
			a := newTestAdapter(t, f)
			if _, err := a.Connect(t.Context(), "dbx_1"); err != nil { // creates the pin
				t.Fatal(err)
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatal(err)
			}
			err := a.Destroy(t.Context(), "dbx_1", poddomain.DestroyOpts{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v", err)
			}
			_, statErr := os.Stat(file)
			if tc.gone && !os.IsNotExist(statErr) {
				t.Errorf("pin survives destroy: %v", statErr)
			}
			if !tc.gone && statErr != nil {
				t.Errorf("pin dropped by failed destroy: %v", statErr)
			}
		})
	}
}

// A changed key is not a gateway-warmup flake: waiting out the
// readiness budget would only repeat the refusal, so Forward
// fails at once and names the pin file.
func TestForwardHostKeyMismatchFailsFastNamingPin(t *testing.T) {
	file := pinFile(t)
	a := newTestAdapter(t, &fakeClient{})
	conn, _ := a.Connect(t.Context(), "dbx_1")
	rc := conn.(*runloopConnector)
	rc.sshReadyTimeout = time.Hour
	calls := 0
	rc.checkSSH = func(_ context.Context, _, _ string) error {
		calls++
		return fmt.Errorf("%w: @@@ REMOTE HOST IDENTIFICATION HAS CHANGED! @@@",
			errors.New("exit status 255"))
	}
	rc.startForward = nil
	_, err := conn.Forward(t.Context(), 8080, 80)
	if err == nil || !strings.Contains(err.Error(), file) {
		t.Fatalf("err = %v, want it to name %s", err, file)
	}
	if calls != 1 {
		t.Errorf("checkSSH calls = %d, want 1 (no retry)", calls)
	}
}
