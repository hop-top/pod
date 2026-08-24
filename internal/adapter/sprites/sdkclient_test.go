package sprites

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The lifecycle CRUD rides plain REST inside sprites-go, so an
// httptest server behind WithBaseURL exercises the production
// chain end to end: method, path, auth header, body shape, and
// error mapping. Exec/files/proxy ride the SDK's WebSocket
// control channels and are covered by the integration test
// instead — there is no REST fallback to fake.

func TestNewSDKClient_EmptyToken(t *testing.T) {
	if _, err := NewSDKClient(""); err == nil {
		t.Fatal("expected error for empty token")
	}
}

func TestNewSDKClient_Valid(t *testing.T) {
	c, err := NewSDKClient("tok")
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	if c == nil {
		t.Fatal("nil client")
	}
}

// recordedRequest captures what the SDK put on the wire.
type recordedRequest struct {
	method string
	path   string
	auth   string
	body   []byte
}

func TestSDKClient_CreateSprite(t *testing.T) {
	var rec recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			rec.method = r.Method
			rec.path = r.URL.Path
			rec.auth = r.Header.Get("Authorization")
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			rec.body = body
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(
				[]byte(`{"name":"demo"}`),
			)
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	err = c.CreateSprite(
		context.Background(), "demo", SpriteConfig{
			CPUs:      2,
			RAMMB:     4096,
			StorageGB: 10,
			Region:    "ord",
		},
	)
	if err != nil {
		t.Fatalf("CreateSprite: %v", err)
	}

	if rec.method != http.MethodPost {
		t.Errorf("method = %q, want POST", rec.method)
	}
	if rec.path != "/v1/sprites" {
		t.Errorf("path = %q, want /v1/sprites", rec.path)
	}
	if rec.auth != "Bearer tok" {
		t.Errorf("auth = %q, want Bearer tok", rec.auth)
	}

	var req struct {
		Name   string `json:"name"`
		Config *struct {
			RAMMB     int    `json:"ram_mb"`
			CPUs      int    `json:"cpus"`
			Region    string `json:"region"`
			StorageGB int    `json:"storage_gb"`
		} `json:"config"`
	}
	if err := json.Unmarshal(rec.body, &req); err != nil {
		t.Fatalf("body %q: %v", rec.body, err)
	}
	if req.Name != "demo" {
		t.Errorf("body name = %q, want demo", req.Name)
	}
	if req.Config == nil {
		t.Fatal("body config missing")
	}
	if req.Config.CPUs != 2 || req.Config.RAMMB != 4096 ||
		req.Config.StorageGB != 10 ||
		req.Config.Region != "ord" {
		t.Errorf("body config = %+v", *req.Config)
	}
}

// TestSDKClient_CreateSpriteZeroConfig pins that an all-zero
// SpriteConfig is sent as no config at all, leaving sizing to
// the platform default instead of requesting 0 of everything.
func TestSDKClient_CreateSpriteZeroConfig(t *testing.T) {
	var rec recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			rec.body = body
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"name":"demo"}`))
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	if err := c.CreateSprite(
		context.Background(), "demo", SpriteConfig{},
	); err != nil {
		t.Fatalf("CreateSprite: %v", err)
	}

	var req map[string]json.RawMessage
	if err := json.Unmarshal(rec.body, &req); err != nil {
		t.Fatalf("body %q: %v", rec.body, err)
	}
	if _, ok := req["config"]; ok {
		t.Errorf("zero config serialized: %s", rec.body)
	}
}

func TestSDKClient_CreateSpriteError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(
				`{"error":"sprite_creation_rate_limited",` +
					`"message":"slow down"}`,
			))
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	err = c.CreateSprite(
		context.Background(), "demo", SpriteConfig{},
	)
	if err == nil ||
		!strings.Contains(err.Error(), "slow down") {
		t.Fatalf("err = %v, want structured API error", err)
	}
}

func TestSDKClient_GetSprite(t *testing.T) {
	var rec recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			rec.method = r.Method
			rec.path = r.URL.Path
			rec.auth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(
				`{"name":"demo","status":"warm",` +
					`"primary_region":"ord",` +
					`"url":"https://demo.sprites.dev"}`,
			))
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	info, err := c.GetSprite(context.Background(), "demo")
	if err != nil {
		t.Fatalf("GetSprite: %v", err)
	}

	if rec.method != http.MethodGet {
		t.Errorf("method = %q, want GET", rec.method)
	}
	if rec.path != "/v1/sprites/demo" {
		t.Errorf("path = %q, want /v1/sprites/demo", rec.path)
	}
	if rec.auth != "Bearer tok" {
		t.Errorf("auth = %q, want Bearer tok", rec.auth)
	}
	want := SpriteInfo{
		Name:   "demo",
		Status: "warm",
		Region: "ord",
		URL:    "https://demo.sprites.dev",
	}
	if *info != want {
		t.Errorf("info = %+v, want %+v", *info, want)
	}
}

func TestSDKClient_GetSpriteNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	_, err = c.GetSprite(context.Background(), "gone")
	if err == nil ||
		!strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want not-found", err)
	}
}

func TestSDKClient_DeleteSprite(t *testing.T) {
	var rec recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			rec.method = r.Method
			rec.path = r.URL.Path
			rec.auth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusNoContent)
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	if err := c.DeleteSprite(
		context.Background(), "demo",
	); err != nil {
		t.Fatalf("DeleteSprite: %v", err)
	}
	if rec.method != http.MethodDelete {
		t.Errorf("method = %q, want DELETE", rec.method)
	}
	if rec.path != "/v1/sprites/demo" {
		t.Errorf("path = %q, want /v1/sprites/demo", rec.path)
	}
	if rec.auth != "Bearer tok" {
		t.Errorf("auth = %q, want Bearer tok", rec.auth)
	}
}

func TestSDKClient_DeleteSpriteError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(
				`{"error":"internal","message":"kaboom"}`,
			))
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	err = c.DeleteSprite(context.Background(), "demo")
	if err == nil ||
		!strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("err = %v, want structured API error", err)
	}
}

// Files ride the REST fs endpoints, not the SDK's WebSocket
// control ops — the live control channel never answers
// fs.read/fs.write and the SDK waits forever. These tests pin
// the transport: an httptest server SEES the file ops as plain
// HTTP. A regression back to Fs*Control turns these red because
// no HTTP request would arrive.

func TestSDKClient_ReadFileViaREST(t *testing.T) {
	var rec recordedRequest
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			rec.method = r.Method
			rec.path = r.URL.Path
			rec.auth = r.Header.Get("Authorization")
			query = r.URL.Query()
			_, _ = w.Write([]byte("payload"))
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	data, err := c.ReadFile(
		context.Background(), "demo", "/tmp/x.txt",
	)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "payload" {
		t.Errorf("data = %q, want payload", data)
	}
	if rec.method != http.MethodGet {
		t.Errorf("method = %q, want GET", rec.method)
	}
	if rec.path != "/v1/sprites/demo/fs/read" {
		t.Errorf("path = %q, want /v1/sprites/demo/fs/read",
			rec.path)
	}
	if rec.auth != "Bearer tok" {
		t.Errorf("auth = %q, want Bearer tok", rec.auth)
	}
	if got := query.Get("path"); got != "/tmp/x.txt" {
		t.Errorf("query path = %q, want /tmp/x.txt", got)
	}
	if got := query.Get("workingDir"); got != "/home/sprite" {
		t.Errorf("workingDir = %q, want /home/sprite", got)
	}
}

func TestSDKClient_ReadFileNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	_, err = c.ReadFile(
		context.Background(), "demo", "/tmp/absent",
	)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if !strings.Contains(err.Error(), "demo") {
		t.Errorf("error %q does not name the sprite", err)
	}
}

func TestSDKClient_WriteFileViaREST(t *testing.T) {
	var rec recordedRequest
	var query url.Values
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			rec.method = r.Method
			rec.path = r.URL.Path
			rec.auth = r.Header.Get("Authorization")
			query = r.URL.Query()
			rec.body, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
		},
	))
	defer srv.Close()

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	if err := c.WriteFile(
		context.Background(), "demo", "/tmp/x.txt",
		[]byte("payload"),
	); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if rec.method != http.MethodPut {
		t.Errorf("method = %q, want PUT", rec.method)
	}
	if rec.path != "/v1/sprites/demo/fs/write" {
		t.Errorf("path = %q, want /v1/sprites/demo/fs/write",
			rec.path)
	}
	if rec.auth != "Bearer tok" {
		t.Errorf("auth = %q, want Bearer tok", rec.auth)
	}
	if string(rec.body) != "payload" {
		t.Errorf("body = %q, want payload", rec.body)
	}
	if got := query.Get("path"); got != "/tmp/x.txt" {
		t.Errorf("query path = %q, want /tmp/x.txt", got)
	}
	if got := query.Get("workingDir"); got != "/home/sprite" {
		t.Errorf("workingDir = %q, want /home/sprite", got)
	}
}

// TestSDKClient_DefaultDeadlineBoundsStalledOp pins the fix for
// the live hang: an operation against a stalled backend must
// fail with a deadline error naming the op and sprite even when
// the caller brought a context with no deadline — never wedge.
// The test-side timer is the watchdog: if the call outlives it,
// the default deadline stopped being applied.
func TestSDKClient_DefaultDeadlineBoundsStalledOp(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			<-release // stall until test end
		},
	))
	// LIFO: release the handler first, then Close can finish.
	defer srv.Close()
	defer close(release)

	c, err := NewSDKClient(
		"tok", WithBaseURL(srv.URL),
		WithOpTimeout(100*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}

	type res struct{ err error }
	done := make(chan res, 1)
	go func() {
		_, err := c.GetSprite(context.Background(), "demo")
		done <- res{err}
	}()

	select {
	case r := <-done:
		if r.err == nil {
			t.Fatal("expected deadline error")
		}
		if !strings.Contains(r.err.Error(), "get") ||
			!strings.Contains(r.err.Error(), "demo") {
			t.Errorf("error %q does not name op+sprite", r.err)
		}
		if !errors.Is(r.err, context.DeadlineExceeded) {
			t.Errorf("error %q is not DeadlineExceeded", r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("GetSprite wedged: default deadline not applied")
	}
}

// TestSDKClient_CallerDeadlineWins pins that a caller-supplied
// deadline is honored as-is: the 100ms caller budget cuts the
// stalled call off, not the (much longer) default.
func TestSDKClient_CallerDeadlineWins(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			<-release
		},
	))
	// LIFO: release the handler first, then Close can finish.
	defer srv.Close()
	defer close(release)

	c, err := NewSDKClient("tok", WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 100*time.Millisecond,
	)
	defer cancel()
	start := time.Now()
	_, err = c.GetSprite(ctx, "demo")
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("caller deadline ignored: took %s", took)
	}
}

// TestBounded_WedgedFnStillReturns pins the belt-and-braces
// layer against the exact SDK failure mode found live: a call
// that ignores its context entirely (the control-channel file
// ops) must still return a deadline error to the caller — the
// goroutine is abandoned rather than the CLI.
func TestBounded_WedgedFnStillReturns(t *testing.T) {
	release := make(chan struct{})
	defer close(release)

	type res struct {
		v   string
		err error
	}
	done := make(chan res, 1)
	go func() {
		v, err := bounded(
			context.Background(), 100*time.Millisecond,
			"write file on", "demo",
			func(context.Context) (string, error) {
				<-release // ignores ctx, like FsWriteControl
				return "", nil
			},
		)
		done <- res{v, err}
	}()

	select {
	case r := <-done:
		if r.err == nil {
			t.Fatal("expected deadline error")
		}
		if !strings.Contains(r.err.Error(), "demo") ||
			!strings.Contains(r.err.Error(), "write file") {
			t.Errorf("error %q does not name op+sprite", r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bounded wedged with a ctx-ignoring fn")
	}
}

// TestBounded_PartialValueSurvivesError pins the Exec contract:
// a non-zero exit returns an error AND the captured streams.
func TestBounded_PartialValueSurvivesError(t *testing.T) {
	v, err := bounded(
		context.Background(), time.Second, "exec on", "demo",
		func(context.Context) (string, error) {
			return "partial", errors.New("exit code 3")
		},
	)
	if err == nil {
		t.Fatal("expected error")
	}
	if v != "partial" {
		t.Errorf("value = %q, want partial", v)
	}
}
