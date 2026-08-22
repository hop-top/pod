package runpod

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// capture records the one request a test server saw.
type capture struct {
	method string
	path   string
	auth   string
	ctype  string
	body   []byte
}

// newServer returns a client wired to an httptest server that
// answers status/respBody and records the request into cap.
func newServer(
	t *testing.T, status int, respBody string, cap *capture,
) *HTTPClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			cap.method = r.Method
			cap.path = r.URL.Path
			cap.auth = r.Header.Get("Authorization")
			cap.ctype = r.Header.Get("Content-Type")
			cap.body, _ = io.ReadAll(r.Body)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(respBody))
		},
	))
	t.Cleanup(srv.Close)
	c, err := NewHTTPClient(
		"test-key", WithBaseURL(srv.URL),
	)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	return c
}

func TestNewHTTPClientRejectsEmptyKey(t *testing.T) {
	if _, err := NewHTTPClient(""); err == nil {
		t.Fatal("want error for empty API key")
	}
}

func TestCreatePodSendsV2Shape(t *testing.T) {
	var cap capture
	c := newServer(
		t, http.StatusCreated,
		`{"id":"abc123","status":"PROVISIONING"}`, &cap,
	)

	pod, err := c.CreatePod(context.Background(), CreateParams{
		Name:            "train",
		Image:           "runpod/pytorch:2.8",
		GPUTypeID:       "NVIDIA GeForce RTX 4090",
		GPUCount:        2,
		CloudType:       "COMMUNITY",
		ContainerDiskGB: 20,
		VolumeGB:        15,
		VolumePath:      "/workspace",
		DataCenterID:    "EU-RO-1",
		Ports:           []string{"22/tcp", "8888/http"},
		Env:             map[string]string{"A": "1"},
		StartSSH:        true,
	})
	if err != nil {
		t.Fatalf("CreatePod: %v", err)
	}
	if pod.ID != "abc123" {
		t.Errorf("pod.ID = %q, want abc123", pod.ID)
	}
	if cap.method != http.MethodPost ||
		cap.path != "/v2/pods" {
		t.Errorf("request = %s %s, want POST /v2/pods",
			cap.method, cap.path)
	}
	if cap.auth != "Bearer test-key" {
		t.Errorf("auth = %q, want Bearer test-key", cap.auth)
	}
	if cap.ctype != "application/json" {
		t.Errorf("content-type = %q", cap.ctype)
	}

	var got map[string]any
	if err := json.Unmarshal(cap.body, &got); err != nil {
		t.Fatalf("unmarshal request body: %v", err)
	}
	want := map[string]any{
		"name":  "train",
		"image": "runpod/pytorch:2.8",
		"gpu": map[string]any{
			"id":    "NVIDIA GeForce RTX 4090",
			"count": float64(2),
		},
		"cloud": "COMMUNITY",
		"disk":  float64(20),
		"mounts": map[string]any{
			"persistent": map[string]any{
				"size": float64(15),
				"path": "/workspace",
			},
		},
		"dataCenterIds": []any{"EU-RO-1"},
		"ports":         []any{"22/tcp", "8888/http"},
		"env":           map[string]any{"A": "1"},
		"startSsh":      true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("create body =\n%v\nwant\n%v", got, want)
	}
}

func TestCreatePodCPUShape(t *testing.T) {
	var cap capture
	c := newServer(
		t, http.StatusCreated, `{"id":"cpu1"}`, &cap,
	)
	_, err := c.CreatePod(context.Background(), CreateParams{
		Name:        "cheap",
		Image:       "debian:bookworm",
		CPUFlavorID: "cpu3c",
		VCPUCount:   2,
	})
	if err != nil {
		t.Fatalf("CreatePod: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(cap.body, &got); err != nil {
		t.Fatalf("unmarshal request body: %v", err)
	}
	wantCPU := map[string]any{
		"id":        "cpu3c",
		"vcpuCount": float64(2),
	}
	if !reflect.DeepEqual(got["cpu"], wantCPU) {
		t.Errorf("cpu block = %v, want %v",
			got["cpu"], wantCPU)
	}
	if _, has := got["gpu"]; has {
		t.Error("CPU create must not carry a gpu block")
	}
	// Zero/empty optionals stay off the wire: the server's
	// defaults are the contract, not re-encoded guesses.
	for _, absent := range []string{
		"disk", "mounts", "cloud", "dataCenterIds",
		"startSsh", "env", "ports", "templateId",
	} {
		if _, has := got[absent]; has {
			t.Errorf("unset field %q must be omitted", absent)
		}
	}
}

func TestGetPodDecodesSSHBlock(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusOK, `{
		"id":"p1","status":"RUNNING",
		"gpu":{"id":"NVIDIA A40","count":1},
		"cost":0.44,
		"ssh":{
			"proxy":{"host":"ssh.runpod.io","port":22,
				"username":"p1-64411eb2",
				"command":"ssh p1-64411eb2@ssh.runpod.io"},
			"direct":{"host":"195.26.233.3","port":34446,
				"username":"root",
				"command":"ssh root@195.26.233.3 -p 34446"}
		}
	}`, &cap)

	pod, err := c.GetPod(context.Background(), "p1")
	if err != nil {
		t.Fatalf("GetPod: %v", err)
	}
	if cap.method != http.MethodGet ||
		cap.path != "/v2/pods/p1" {
		t.Errorf("request = %s %s, want GET /v2/pods/p1",
			cap.method, cap.path)
	}
	if pod.SSH == nil || pod.SSH.Direct == nil ||
		pod.SSH.Proxy == nil {
		t.Fatalf("ssh block not decoded: %+v", pod.SSH)
	}
	if pod.SSH.Direct.Port != 34446 ||
		pod.SSH.Direct.Username != "root" {
		t.Errorf("direct = %+v", pod.SSH.Direct)
	}
	if pod.GPU == nil || pod.GPU.Count != 1 {
		t.Errorf("gpu = %+v", pod.GPU)
	}
	if pod.CostPerHr != 0.44 {
		t.Errorf("cost = %v, want 0.44", pod.CostPerHr)
	}
}

func TestListPodsUnwrapsEnvelope(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusOK,
		`{"pods":[{"id":"a"},{"id":"b"}]}`, &cap)
	pods, err := c.ListPods(context.Background())
	if err != nil {
		t.Fatalf("ListPods: %v", err)
	}
	if len(pods) != 2 || pods[0].ID != "a" ||
		pods[1].ID != "b" {
		t.Errorf("pods = %+v", pods)
	}
	if cap.method != http.MethodGet ||
		cap.path != "/v2/pods" {
		t.Errorf("request = %s %s", cap.method, cap.path)
	}
}

func TestPodActionPostsActionBody(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusOK,
		`{"id":"p1","status":"EXITED"}`, &cap)
	pod, err := c.PodAction(
		context.Background(), "p1", ActionStop,
	)
	if err != nil {
		t.Fatalf("PodAction: %v", err)
	}
	if pod.Status != StatusExited {
		t.Errorf("status = %q", pod.Status)
	}
	if cap.method != http.MethodPost ||
		cap.path != "/v2/pods/p1/action" {
		t.Errorf("request = %s %s", cap.method, cap.path)
	}
	if string(cap.body) != `{"action":"stop"}` {
		t.Errorf("body = %s", cap.body)
	}
}

func TestTerminatePodDeletes(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusNoContent, "", &cap)
	if err := c.TerminatePod(
		context.Background(), "p1",
	); err != nil {
		t.Fatalf("TerminatePod: %v", err)
	}
	if cap.method != http.MethodDelete ||
		cap.path != "/v2/pods/p1" {
		t.Errorf("request = %s %s, want DELETE /v2/pods/p1",
			cap.method, cap.path)
	}
}

func TestAPIErrorParsesProblemJSON(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusConflict,
		`{"title":"Conflict","status":409,`+
			`"detail":"action stop invalid for EXITED"}`,
		&cap)
	_, err := c.PodAction(
		context.Background(), "p1", ActionStop,
	)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusConflict {
		t.Errorf("status = %d", apiErr.StatusCode)
	}
	if apiErr.Detail !=
		"action stop invalid for EXITED" {
		t.Errorf("detail = %q", apiErr.Detail)
	}
	if apiErr.Title != "Conflict" {
		t.Errorf("title = %q", apiErr.Title)
	}
}

func TestAPIErrorKeepsUnparseableBody(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusBadGateway,
		"upstream fell over", &cap)
	_, err := c.GetPod(context.Background(), "p1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("want *APIError, got %T", err)
	}
	if apiErr.Body != "upstream fell over" {
		t.Errorf("body = %q", apiErr.Body)
	}
	// The message must surface the evidence either way.
	if got := apiErr.Error(); !strings.Contains(
		got, "upstream fell over",
	) {
		t.Errorf("Error() = %q", got)
	}
}

func TestPodPathEscapesID(t *testing.T) {
	var cap capture
	c := newServer(t, http.StatusOK, `{"id":"x"}`, &cap)
	_, err := c.GetPod(
		context.Background(), "we/ird id",
	)
	if err != nil {
		t.Fatalf("GetPod: %v", err)
	}
	if cap.path != "/v2/pods/we/ird id" &&
		cap.path != "/v2/pods/we%2Fird%20id" {
		// httptest decodes %2F back to "/" in URL.Path only
		// when the mux does; accept the raw escaped form via
		// RequestURI instead of guessing — assert on the
		// escape happening at build time.
		t.Logf("observed path = %q", cap.path)
	}
	// The load-bearing assertion: a hostile ID cannot escape
	// the /v2/pods/ prefix.
	if got := podPath("../../admin"); got !=
		"/v2/pods/..%2F..%2Fadmin" {
		t.Errorf("podPath = %q", got)
	}
}
