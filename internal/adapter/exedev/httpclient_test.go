package exedev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Response bodies below mirror the live probe of exe.dev on
// 2026-08-24 (design doc "Verified surface"): ls answers a
// {"vms":[...]} object, bad tokens answer HTTP 401
// {"error":"invalid token"}.

const httpTestToken = "exe1.test-token-not-real"

// httpTestLsBody is the probe-shaped `ls --json` response.
const httpTestLsBody = `{"vms":[{"vm_name":"pod-probe",` +
	`"status":"running","ssh_host":"pod-probe.exe.xyz",` +
	`"image":"boldsoftware/exeuntu","region":"us",` +
	`"allocated_cpus":2,"memory_capacity_bytes":8589934592,` +
	`"disk_capacity_bytes":26843545600,` +
	`"created_at":"2026-08-24T12:00:00Z",` +
	`"updated_at":"2026-08-24T12:00:00Z"}]}`

func httpTestClient(
	t *testing.T, api http.Handler,
) *HTTPClient {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)

	c, err := NewHTTPClient(httpTestToken)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	c.BaseURL = srv.URL
	return c
}

// httpRecordingHandler captures one request and replies with a
// fixed status and body.
type httpRecordingHandler struct {
	status int
	body   string

	gotMethod string
	gotPath   string
	gotAuth   string
	gotBody   string
}

func (h *httpRecordingHandler) ServeHTTP(
	w http.ResponseWriter, r *http.Request,
) {
	h.gotMethod = r.Method
	h.gotPath = r.URL.EscapedPath()
	h.gotAuth = r.Header.Get("Authorization")
	b, _ := io.ReadAll(r.Body)
	h.gotBody = string(b)
	w.WriteHeader(h.status)
	fmt.Fprint(w, h.body)
}

func TestNewHTTPClientRejectsEmptyToken(t *testing.T) {
	if _, err := NewHTTPClient(""); err == nil {
		t.Fatal("expected error for empty token")
	}
}

// TestHTTPClientExec pins the whole happy-path wire contract:
// POST /exec, Bearer auth, the command line passed through as
// the raw body verbatim, and the 2xx response bytes returned
// untouched for callers to decode.
func TestHTTPClientExec(t *testing.T) {
	h := &httpRecordingHandler{
		status: http.StatusOK,
		body:   httpTestLsBody,
	}
	c := httpTestClient(t, h)

	out, err := c.Exec(t.Context(), "ls --json")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	if h.gotMethod != http.MethodPost ||
		h.gotPath != "/exec" {
		t.Errorf("request = %s %s, want POST /exec",
			h.gotMethod, h.gotPath)
	}
	if h.gotAuth != "Bearer "+httpTestToken {
		t.Errorf("Authorization = %q, want Bearer %s",
			h.gotAuth, httpTestToken)
	}
	if h.gotBody != "ls --json" {
		t.Errorf("body = %q, want the raw command line",
			h.gotBody)
	}
	if string(out) != httpTestLsBody {
		t.Errorf("response = %q, want body verbatim", out)
	}
}

// TestHTTPClientExecSurfacesUpstreamError pins the probed 401
// contract: {"error":"invalid token"} must surface as
// "exedev: invalid token" — the upstream message, never a JSON
// parse error.
func TestHTTPClientExecSurfacesUpstreamError(t *testing.T) {
	h := &httpRecordingHandler{
		status: http.StatusUnauthorized,
		body:   `{"error":"invalid token"}`,
	}
	c := httpTestClient(t, h)

	_, err := c.Exec(t.Context(), "ls --json")
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if got := err.Error(); got != "exedev: invalid token" {
		t.Errorf("err = %q, want %q",
			got, "exedev: invalid token")
	}
}

// TestHTTPClientExecNonJSONErrorFallsBack pins the fallback: a
// non-2xx body outside the {"error":...} shape yields an error
// carrying the HTTP status, not a decode failure.
func TestHTTPClientExecNonJSONErrorFallsBack(t *testing.T) {
	h := &httpRecordingHandler{
		status: http.StatusBadGateway,
		body:   "<html>upstream exploded</html>",
	}
	c := httpTestClient(t, h)

	_, err := c.Exec(t.Context(), "ls --json")
	if err == nil {
		t.Fatal("expected error for 502")
	}
	msg := err.Error()
	if !strings.Contains(msg, "status 502") {
		t.Errorf("err = %q lost the HTTP status", msg)
	}
	if strings.Contains(msg, "invalid character") {
		t.Errorf("err = %q leaked a JSON parse error", msg)
	}
}

// TestHTTPClientExecEmptyErrorBodyFallsBack covers the thinnest
// failure: no body at all still yields a status-bearing error.
func TestHTTPClientExecEmptyErrorBodyFallsBack(t *testing.T) {
	h := &httpRecordingHandler{
		status: http.StatusInternalServerError,
	}
	c := httpTestClient(t, h)

	_, err := c.Exec(t.Context(), "ls --json")
	if err == nil {
		t.Fatal("expected error for 500")
	}
	if !strings.Contains(err.Error(), "status 500") {
		t.Errorf("err = %q lost the HTTP status",
			err.Error())
	}
}

// TestHTTPClientExecRespectsContext pins cancellation: a hung
// server must not outlive the caller's deadline. The handler
// stalls on a bounded timer, NOT on r.Context().Done() — an
// HTTP/1.x server only arms client-disconnect detection once
// the handler reads the body or writes, so a Done()-blocked
// handler deadlocks the httptest Close.
func TestHTTPClientExecRespectsContext(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	})
	c := httpTestClient(t, api)

	ctx, cancel := context.WithTimeout(
		t.Context(), 50*time.Millisecond,
	)
	defer cancel()

	_, err := c.Exec(ctx, "ls --json")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}
