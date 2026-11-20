//go:build unix

package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/runtime"
)

// fakeSessionAPI serves handler on a unix socket in a short temp dir
// and returns a client for it with a token file.
func fakeSessionAPI(t *testing.T, h http.HandlerFunc) *runtime.SessionClient {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "podsc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	tok := filepath.Join(dir, "tok")
	if err := os.WriteFile(tok, []byte("pod-test-token-0001\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := runtime.NewSessionClient(sock, "file://"+tok)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func apiError(w http.ResponseWriter, status int, code, reason, msg string) {
	w.WriteHeader(status)
	e := map[string]any{"code": code, "message": msg}
	if reason != "" {
		e["reason"] = reason
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"error": e})
}

func TestSessionClientCreateSendsPathsOnly(t *testing.T) {
	var body []byte
	c := fakeSessionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/sessions" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer pod-test-token-0001" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"id":"s-1","request_id":"r1","harness":"claude","workspace":"/w"}`))
	})
	ds := []runtime.DeclaredSecret{{Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN"}}
	rec, err := c.Create(context.Background(), runtime.SessionSpec{
		RequestID: "r1", Harness: "claude", Workspace: "/w",
		Credentials: runtime.SessionCredentials(ds, "claude"),
	})
	if err != nil || rec.ID != "s-1" {
		t.Fatalf("Create = %+v, %v", rec, err)
	}
	want := `{"request_id":"r1","harness":"claude","workspace":"/w","credentials":[{"env":"CLAUDE_CODE_OAUTH_TOKEN","file":"/var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN"}]}`
	if string(body) != want {
		t.Errorf("body = %s\nwant   %s", body, want)
	}
}

func TestSessionClientStartStopDecode(t *testing.T) {
	c := fakeSessionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sessions/s-1/start":
			_, _ = w.Write([]byte(`{"session":"s-1","state":"running","generation":1,"started":true}`))
		case "/v1/sessions/s-1/stop":
			_, _ = w.Write([]byte(`{"session":"s-1","state":"stopped","generation":1,"reason":"requested","stopped":true}`))
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	st, err := c.Start(context.Background(), "s-1")
	if err != nil || st.State != "running" || !st.Started || st.Generation != 1 {
		t.Errorf("Start = %+v, %v", st, err)
	}
	sp, err := c.Stop(context.Background(), "s-1")
	if err != nil || sp.State != "stopped" || !sp.Stopped || sp.Reason != "requested" {
		t.Errorf("Stop = %+v, %v", sp, err)
	}
}

func TestSessionClientEventsKeepsRawBody(t *testing.T) {
	const raw = `{"session":"s-1","head":2,"records":[{"seq":1,"kind":"state","gen":1},{"seq":2,"kind":"output","gen":1,"native":"x"}]}`
	c := fakeSessionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "after=1&limit=50" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(raw))
	})
	ev, err := c.Events(context.Background(), "s-1", 1, 50)
	if err != nil || ev.Head != 2 || len(ev.Records) != 2 || ev.Records[1].Native != "x" || string(ev.Raw) != raw {
		t.Errorf("Events = %+v, %v", ev, err)
	}
}

func TestSessionClientErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   runtime.SessionError
	}{
		{"credentials", 422,
			`{"error":{"code":"credentials_not_ready","reason":"credentials","message":"CLAUDE_CODE_OAUTH_TOKEN: /var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN: no such file"}}`,
			runtime.SessionError{Status: 422, Code: "credentials_not_ready", Reason: "credentials",
				Message: "CLAUDE_CODE_OAUTH_TOKEN: /var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN: no such file"}},
		{"no reason", 404, `{"error":{"code":"not_found","message":"no such session"}}`,
			runtime.SessionError{Status: 404, Code: "not_found", Message: "no such session"}},
		{"unauthorized without body", 401, ``,
			runtime.SessionError{Status: 401, Code: "http_401", Message: "Unauthorized"}},
		// a body that is not the API's shape is never echoed
		{"foreign body not echoed", 502, `<html>upstream said: TOP-SECRET-9</html>`,
			runtime.SessionError{Status: 502, Code: "http_502", Message: "Bad Gateway"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeSessionAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := c.Start(context.Background(), "s-1")
			var se *runtime.SessionError
			if !errors.As(err, &se) {
				t.Fatalf("err = %T %v, want *SessionError", err, err)
			}
			if *se != tc.want {
				t.Errorf("got %+v\nwant %+v", *se, tc.want)
			}
			if strings.Contains(err.Error(), "TOP-SECRET") {
				t.Errorf("foreign body echoed: %v", err)
			}
		})
	}
}

func TestSessionClientCreateErrorsArePlain(t *testing.T) {
	c := fakeSessionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		apiError(w, 400, "invalid_request", "", "credentials: env FOO not allowed for claude")
	})
	_, err := c.Create(context.Background(), runtime.SessionSpec{RequestID: "r", Harness: "claude"})
	var se *runtime.SessionError
	if !errors.As(err, &se) || se.Status != 400 || se.Code != "invalid_request" {
		t.Errorf("err = %v", err)
	}
}

func TestSessionClientUnreachableIsNotAnAPIError(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.Join(dir, "tok")
	if err := os.WriteFile(tok, []byte("pod-test-token-0001"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := runtime.NewSessionClient(filepath.Join(dir, "none.sock"), tok)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Start(context.Background(), "s-1")
	var se *runtime.SessionError
	if err == nil || errors.As(err, &se) {
		t.Errorf("err = %v, want a transport error", err)
	}
	if strings.Contains(err.Error(), "pod-test-token-0001") {
		t.Errorf("token in error: %v", err)
	}
}

func TestNewSessionClientRefusesMissingOrEmptyToken(t *testing.T) {
	dir := t.TempDir()
	if _, err := runtime.NewSessionClient("/x", filepath.Join(dir, "none")); err == nil {
		t.Error("missing token file accepted")
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.NewSessionClient("/x", empty); err == nil {
		t.Error("empty token file accepted")
	}
}
