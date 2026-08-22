package runloop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Response bodies below are LIVE-CAPTURED: recorded verbatim from
// api.runloop.ai on 2026-08-22 against devbox
// dbx_34BdJlUZtqFqpVqE3ad0f (create, wait_for_status,
// execute_async, executions get/wait, create_ssh_key redacted to
// a placeholder key). Upload/download bodies remain spec-derived:
// upload answers EmptyRecord and download raw bytes, neither of
// which carries structure worth re-capturing.

const testKey = "test-key-not-real"

func newTestClient(
	t *testing.T, api http.Handler,
) *HTTPClient {
	t.Helper()
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)

	c, err := NewHTTPClient(
		testKey, WithBaseURL(srv.URL),
	)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	return c
}

// recordingHandler captures one request and replies with a fixed
// status and body.
type recordingHandler struct {
	status int
	body   string

	gotMethod string
	gotPath   string
	gotAuth   string
	gotCT     string
	gotBody   string
}

func (h *recordingHandler) ServeHTTP(
	w http.ResponseWriter, r *http.Request,
) {
	h.gotMethod = r.Method
	h.gotPath = r.URL.EscapedPath()
	h.gotAuth = r.Header.Get("Authorization")
	h.gotCT = r.Header.Get("Content-Type")
	b, _ := io.ReadAll(r.Body)
	h.gotBody = string(b)
	w.WriteHeader(h.status)
	fmt.Fprint(w, h.body)
}

// Live-captured DevboxView bodies: create answers status
// "provisioning"; wait_for_status answers "running" once booted.
const (
	devboxViewProvisioning = `{"id": "dbx_34BdJlUZtqFqpVqE3ad0f", "name": "pod-sync-async-probe", "status": "provisioning", "create_time_ms": 1787412352515, "initiator_type": "unknown", "initiator_id": "", "metadata": {}, "launch_parameters": {"resource_size_request": "SMALL", "keep_alive_time_seconds": 900, "architecture": "x86_64", "user_parameters": {"username": "user", "uid": 1000}, "provisioning_tier": "standard"}, "capabilities": [], "state_transitions": [{"status": "provisioning", "transition_time_ms": 1787412352515, "failure_reason": null}]}`

	devboxViewRunning = `{"id": "dbx_34BdJlUZtqFqpVqE3ad0f", "name": "pod-sync-async-probe", "status": "running", "create_time_ms": 1787412352515, "initiator_type": "unknown", "initiator_id": "", "metadata": {}, "launch_parameters": {"resource_size_request": "SMALL", "keep_alive_time_seconds": 900, "architecture": "x86_64", "user_parameters": {"username": "user", "uid": 1000}, "provisioning_tier": "standard"}, "capabilities": [], "state_transitions": [{"status": "provisioning", "transition_time_ms": 1787412352515, "failure_reason": null}, {"status": "initializing", "transition_time_ms": 1787412352788, "failure_reason": null}, {"status": "running", "transition_time_ms": 1787412352908, "failure_reason": null}]}`
)

func TestNewHTTPClientRejectsEmptyKey(t *testing.T) {
	if _, err := NewHTTPClient(""); err == nil {
		t.Fatal("expected error for empty API key")
	}
}

func TestHTTPClientCreateDevbox(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   devboxViewProvisioning,
	}
	c := newTestClient(t, h)

	dbx, err := c.CreateDevbox(t.Context(), CreateParams{
		Name:             "pod-test",
		Environment:      map[string]string{"A": "1"},
		BlueprintName:    "bp",
		KeepAliveSeconds: 600,
		ResourceSize:     "SMALL",
	})
	if err != nil {
		t.Fatalf("CreateDevbox: %v", err)
	}

	if h.gotMethod != http.MethodPost ||
		h.gotPath != "/v1/devboxes" {
		t.Errorf("request = %s %s, want POST /v1/devboxes",
			h.gotMethod, h.gotPath)
	}
	if h.gotAuth != "Bearer "+testKey {
		t.Errorf("Authorization = %q, want Bearer %s",
			h.gotAuth, testKey)
	}
	if h.gotCT != "application/json" {
		t.Errorf("Content-Type = %q", h.gotCT)
	}

	var body struct {
		Name        string            `json:"name"`
		Environment map[string]string `json:"environment_variables"`
		Blueprint   string            `json:"blueprint_name"`
		Launch      struct {
			KeepAlive int64  `json:"keep_alive_time_seconds"`
			Size      string `json:"resource_size_request"`
		} `json:"launch_parameters"`
	}
	if err := json.Unmarshal(
		[]byte(h.gotBody), &body,
	); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if body.Name != "pod-test" ||
		body.Environment["A"] != "1" ||
		body.Blueprint != "bp" ||
		body.Launch.KeepAlive != 600 ||
		body.Launch.Size != "SMALL" {
		t.Errorf("request body = %s", h.gotBody)
	}

	if dbx.ID != "dbx_34BdJlUZtqFqpVqE3ad0f" ||
		dbx.Status != "provisioning" {
		t.Errorf("devbox = %+v", dbx)
	}
}

// TestHTTPClientCreateDevboxOmitsUnsetFields pins the wire
// contract for defaults: zero keep-alive and empty size must not
// appear at all, so Runloop's server-side defaults (1h lifetime,
// SMALL) stay in charge.
func TestHTTPClientCreateDevboxOmitsUnsetFields(
	t *testing.T,
) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   devboxViewProvisioning,
	}
	c := newTestClient(t, h)

	if _, err := c.CreateDevbox(
		t.Context(), CreateParams{},
	); err != nil {
		t.Fatalf("CreateDevbox: %v", err)
	}
	for _, forbidden := range []string{
		"name", "environment_variables",
		"blueprint_name", "launch_parameters",
	} {
		if strings.Contains(h.gotBody, forbidden) {
			t.Errorf(
				"empty params leaked %q into body: %s",
				forbidden, h.gotBody,
			)
		}
	}
}

func TestHTTPClientGetDevbox(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   devboxViewRunning,
	}
	c := newTestClient(t, h)

	dbx, err := c.GetDevbox(
		t.Context(), "dbx_34BdJlUZtqFqpVqE3ad0f",
	)
	if err != nil {
		t.Fatalf("GetDevbox: %v", err)
	}
	wantPath := "/v1/devboxes/dbx_34BdJlUZtqFqpVqE3ad0f"
	if h.gotMethod != http.MethodGet ||
		h.gotPath != wantPath {
		t.Errorf("request = %s %s, want GET %s",
			h.gotMethod, h.gotPath, wantPath)
	}
	if dbx.Status != StatusRunning {
		t.Errorf("status = %q", dbx.Status)
	}
}

func TestHTTPClientWaitForStatus(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   devboxViewRunning,
	}
	c := newTestClient(t, h)

	dbx, err := c.WaitForStatus(
		t.Context(), "dbx_1",
		[]string{"running", "failure"}, 30,
	)
	if err != nil {
		t.Fatalf("WaitForStatus: %v", err)
	}
	if h.gotPath != "/v1/devboxes/dbx_1/wait_for_status" {
		t.Errorf("path = %q", h.gotPath)
	}
	var body struct {
		Statuses []string `json:"statuses"`
		Timeout  int      `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(
		[]byte(h.gotBody), &body,
	); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if len(body.Statuses) != 2 || body.Timeout != 30 {
		t.Errorf("request body = %s", h.gotBody)
	}
	if dbx.Status != StatusRunning {
		t.Errorf("status = %q", dbx.Status)
	}
}

// TestHTTPClientWaitForStatusMaps408 pins the poll-again
// contract: the API answers 408 when the long-poll expires
// without the devbox reaching a requested status, and the client
// must surface that as ErrWaitTimeout, not a generic failure.
func TestHTTPClientWaitForStatusMaps408(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusRequestTimeout,
	}
	c := newTestClient(t, h)

	_, err := c.WaitForStatus(
		t.Context(), "dbx_1", []string{"running"}, 30,
	)
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("err = %v, want ErrWaitTimeout", err)
	}
}

func TestHTTPClientLifecycleVerbs(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*HTTPClient) (*Devbox, error)
		path string
	}{
		{
			"suspend",
			func(c *HTTPClient) (*Devbox, error) {
				return c.SuspendDevbox(t.Context(), "dbx_1")
			},
			"/v1/devboxes/dbx_1/suspend",
		},
		{
			"resume",
			func(c *HTTPClient) (*Devbox, error) {
				return c.ResumeDevbox(t.Context(), "dbx_1")
			},
			"/v1/devboxes/dbx_1/resume",
		},
		{
			"shutdown",
			func(c *HTTPClient) (*Devbox, error) {
				return c.ShutdownDevbox(t.Context(), "dbx_1")
			},
			"/v1/devboxes/dbx_1/shutdown",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &recordingHandler{
				status: http.StatusOK,
				body:   devboxViewRunning,
			}
			c := newTestClient(t, h)
			if _, err := tc.call(c); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if h.gotMethod != http.MethodPost ||
				h.gotPath != tc.path {
				t.Errorf("request = %s %s, want POST %s",
					h.gotMethod, h.gotPath, tc.path)
			}
		})
	}
}

func TestHTTPClientKeepAlive(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   `{}`, // spec: EmptyRecord
	}
	c := newTestClient(t, h)
	if err := c.KeepAlive(
		t.Context(), "dbx_1",
	); err != nil {
		t.Fatalf("KeepAlive: %v", err)
	}
	if h.gotPath != "/v1/devboxes/dbx_1/keep_alive" {
		t.Errorf("path = %q", h.gotPath)
	}
}

func TestHTTPClientExecuteAsync(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   `{"devbox_id": "dbx_34BdJlUZtqFqpVqE3ad0f", "execution_id": "9a6452fb-15c5-4fbc-826d-db0f09191751", "status": "queued", "shell_name": null, "stdout": null, "stderr": null, "exit_status": null, "stdout_truncated": null, "stderr_truncated": null}`,
	}
	c := newTestClient(t, h)

	res, err := c.ExecuteAsync(
		t.Context(), "dbx_1", "echo hello",
	)
	if err != nil {
		t.Fatalf("ExecuteAsync: %v", err)
	}
	if h.gotPath != "/v1/devboxes/dbx_1/execute_async" {
		t.Errorf("path = %q", h.gotPath)
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(
		[]byte(h.gotBody), &body,
	); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if body.Command != "echo hello" {
		t.Errorf("command = %q", body.Command)
	}
	if res.ExecutionID !=
		"9a6452fb-15c5-4fbc-826d-db0f09191751" ||
		res.Status != ExecQueued {
		t.Errorf("result = %+v", res)
	}
	// Null until completion — nil, never a fake zero.
	if res.ExitStatus != nil {
		t.Errorf("exit = %v, want nil", *res.ExitStatus)
	}
}

func TestHTTPClientGetExecution(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   `{"devbox_id": "dbx_34BdJlUZtqFqpVqE3ad0f", "execution_id": "9a6452fb-15c5-4fbc-826d-db0f09191751", "status": "completed", "shell_name": null, "stdout": "async-probe\n", "stderr": "", "exit_status": 0, "stdout_truncated": false, "stderr_truncated": false}`,
	}
	c := newTestClient(t, h)

	res, err := c.GetExecution(
		t.Context(), "dbx_1", "exec-9",
	)
	if err != nil {
		t.Fatalf("GetExecution: %v", err)
	}
	wantPath := "/v1/devboxes/dbx_1/executions/exec-9"
	if h.gotMethod != http.MethodGet ||
		h.gotPath != wantPath {
		t.Errorf("request = %s %s, want GET %s",
			h.gotMethod, h.gotPath, wantPath)
	}
	if res.Status != ExecCompleted ||
		res.Stdout != "async-probe\n" ||
		res.ExitStatus == nil || *res.ExitStatus != 0 {
		t.Errorf("result = %+v", res)
	}
}

// TestHTTPClientWaitForExecution pins the executions long-poll:
// request shape, and that a non-zero exit_status comes back
// verbatim with NO error — judging exit codes is the connector's
// job.
func TestHTTPClientWaitForExecution(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   `{"devbox_id": "dbx_34BdJlUZtqFqpVqE3ad0f", "execution_id": "4961fa50-c0d8-4b3f-be46-f73cc1b00d30", "status": "completed", "shell_name": null, "stdout": "slow-done\n", "stderr": "", "exit_status": 5, "stdout_truncated": false, "stderr_truncated": false}`,
	}
	c := newTestClient(t, h)

	res, err := c.WaitForExecution(
		t.Context(), "dbx_1", "exec-9",
		[]string{ExecCompleted}, 25,
	)
	if err != nil {
		t.Fatalf("WaitForExecution: %v", err)
	}
	wantPath := "/v1/devboxes/dbx_1/executions/exec-9" +
		"/wait_for_status"
	if h.gotMethod != http.MethodPost ||
		h.gotPath != wantPath {
		t.Errorf("request = %s %s, want POST %s",
			h.gotMethod, h.gotPath, wantPath)
	}
	var body struct {
		Statuses []string `json:"statuses"`
		Timeout  int      `json:"timeout_seconds"`
	}
	if err := json.Unmarshal(
		[]byte(h.gotBody), &body,
	); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if len(body.Statuses) != 1 ||
		body.Statuses[0] != ExecCompleted ||
		body.Timeout != 25 {
		t.Errorf("request body = %s", h.gotBody)
	}
	if res.ExitStatus == nil || *res.ExitStatus != 5 {
		t.Errorf("exit = %v, want 5", res.ExitStatus)
	}
}

// TestHTTPClientWaitForExecutionMaps408 pins the poll-again
// contract for executions, same as the devbox wait.
func TestHTTPClientWaitForExecutionMaps408(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusRequestTimeout,
	}
	c := newTestClient(t, h)

	_, err := c.WaitForExecution(
		t.Context(), "dbx_1", "exec-9",
		[]string{ExecCompleted}, 25,
	)
	if !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("err = %v, want ErrWaitTimeout", err)
	}
}

func TestHTTPClientUploadFile(t *testing.T) {
	var gotPathField, gotFileName, gotFile string
	var gotAuth, gotPath string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotPathField = r.FormValue("path")
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Errorf("form file: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		gotFileName = hdr.Filename
		b, _ := io.ReadAll(f)
		gotFile = string(b)
		fmt.Fprint(w, `{}`)
	})
	c := newTestClient(t, api)

	err := c.UploadFile(
		t.Context(), "dbx_1",
		"work/data.txt", []byte("payload"),
	)
	if err != nil {
		t.Fatalf("UploadFile: %v", err)
	}
	if gotPath != "/v1/devboxes/dbx_1/upload_file" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer "+testKey {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotPathField != "work/data.txt" {
		t.Errorf("path field = %q", gotPathField)
	}
	if gotFileName != "data.txt" || gotFile != "payload" {
		t.Errorf("file = %q (%q)", gotFile, gotFileName)
	}
}

func TestHTTPClientDownloadFile(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   "raw-bytes\x00\x01",
	}
	c := newTestClient(t, h)

	data, err := c.DownloadFile(
		t.Context(), "dbx_1", "work/data.bin",
	)
	if err != nil {
		t.Fatalf("DownloadFile: %v", err)
	}
	if h.gotPath != "/v1/devboxes/dbx_1/download_file" {
		t.Errorf("path = %q", h.gotPath)
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(
		[]byte(h.gotBody), &body,
	); err != nil {
		t.Fatalf("decode request body: %v", err)
	}
	if body.Path != "work/data.bin" {
		t.Errorf("path = %q", body.Path)
	}
	if string(data) != "raw-bytes\x00\x01" {
		t.Errorf("data = %q", data)
	}
}

func TestHTTPClientCreateSSHKey(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		// Live-captured DevboxCreateSshKeyView shape: the host is
		// devbox-<uuid>.<org-uuid>.ssh.runloop.ai (NOT the devbox
		// id), the key is PKCS#8 PEM (redacted here), the user is
		// plain "user".
		body: `{"id": "dbx_1", "ssh_private_key": "-----BEGIN PRIVATE KEY-----\nREDACTED\n-----END PRIVATE KEY-----\n", "ssh_user": "user", "url": "devbox-01a02a14-0e01-7682-8100-2a48c5a3f795.01a028ef-2c7a-7863-8100-ec895493d22b.ssh.runloop.ai"}`,
	}
	c := newTestClient(t, h)

	key, err := c.CreateSSHKey(t.Context(), "dbx_1")
	if err != nil {
		t.Fatalf("CreateSSHKey: %v", err)
	}
	if h.gotMethod != http.MethodPost ||
		h.gotPath != "/v1/devboxes/dbx_1/create_ssh_key" {
		t.Errorf("request = %s %s",
			h.gotMethod, h.gotPath)
	}
	wantHost := "devbox-01a02a14-0e01-7682-8100-" +
		"2a48c5a3f795.01a028ef-2c7a-7863-8100-" +
		"ec895493d22b.ssh.runloop.ai"
	if key.URL != wantHost || key.User != "user" ||
		!strings.Contains(
			key.PrivateKey, "PRIVATE KEY",
		) {
		t.Errorf("key = %+v", key)
	}
}

// TestHTTPClientAPIErrorCarriesStatusAndBody pins the error
// contract callers branch on: non-2xx responses become *APIError
// with the status code addressable and the raw body preserved
// (the published spec declares no error schema).
func TestHTTPClientAPIErrorCarriesStatusAndBody(
	t *testing.T,
) {
	h := &recordingHandler{
		status: http.StatusConflict,
		body:   `Devbox already shutdown.`,
	}
	c := newTestClient(t, h)

	_, err := c.ShutdownDevbox(t.Context(), "dbx_1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %T (%v), want *APIError", err, err)
	}
	if apiErr.StatusCode != http.StatusConflict {
		t.Errorf("status = %d", apiErr.StatusCode)
	}
	if !strings.Contains(
		apiErr.Error(), "already shutdown",
	) {
		t.Errorf("error = %q lost the body",
			apiErr.Error())
	}
}

// TestHTTPClientEscapesDevboxID pins URL construction: an ID with
// a path metacharacter must not reshape the request path.
func TestHTTPClientEscapesDevboxID(t *testing.T) {
	h := &recordingHandler{
		status: http.StatusOK,
		body:   devboxViewRunning,
	}
	c := newTestClient(t, h)

	if _, err := c.GetDevbox(
		t.Context(), "dbx/../evil",
	); err != nil {
		t.Fatalf("GetDevbox: %v", err)
	}
	want := "/v1/devboxes/dbx%2F..%2Fevil"
	if h.gotPath != want {
		t.Errorf("path = %q, want %q", h.gotPath, want)
	}
}
