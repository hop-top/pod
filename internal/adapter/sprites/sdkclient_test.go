package sprites

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
