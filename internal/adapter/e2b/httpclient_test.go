package e2b

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Response bodies below mirror the live API verbatim (captured from
// api.e2b.dev and a real sandbox's envd daemon); the tests pin the
// client to those exact shapes.

const testKey = "test-key-not-real"

func newTestClient(
	t *testing.T, api, envd http.Handler,
) *HTTPClient {
	t.Helper()
	apiSrv := httptest.NewServer(api)
	t.Cleanup(apiSrv.Close)

	opts := []HTTPOption{WithBaseURL(apiSrv.URL)}
	if envd != nil {
		envdSrv := httptest.NewServer(envd)
		t.Cleanup(envdSrv.Close)
		opts = append(opts, WithEnvdURL(
			func(sandboxID, clientID string) string {
				return envdSrv.URL
			},
		))
	}

	c, err := NewHTTPClient(testKey, opts...)
	if err != nil {
		t.Fatalf("NewHTTPClient: %v", err)
	}
	return c
}

func TestNewHTTPClientRejectsEmptyKey(t *testing.T) {
	if _, err := NewHTTPClient(""); err == nil {
		t.Fatal("expected error for empty API key")
	}
}

func TestHTTPClientCreateSandbox(t *testing.T) {
	var gotMethod, gotPath, gotKey, gotBody string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotKey = r.Header.Get("X-API-Key")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"alias":"base",`+
			`"clientID":"6532622b",`+
			`"envdVersion":"0.6.10",`+
			`"sandboxID":"ig6tu5115actkvm15zuki",`+
			`"templateID":"rki5dems9wqfm4r03t7g"}`)
	})

	c := newTestClient(t, api, nil)
	info, err := c.CreateSandbox(t.Context(), "base", 120)
	if err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}

	if gotMethod != http.MethodPost ||
		gotPath != "/sandboxes" {
		t.Errorf("request = %s %s, want POST /sandboxes",
			gotMethod, gotPath)
	}
	if gotKey != testKey {
		t.Errorf("X-API-Key = %q, want %q",
			gotKey, testKey)
	}
	want := `{"templateID":"base","timeout":120}`
	if gotBody != want {
		t.Errorf("body = %s, want %s", gotBody, want)
	}
	if info.ID != "ig6tu5115actkvm15zuki" {
		t.Errorf("ID = %q", info.ID)
	}
	if info.Template != "rki5dems9wqfm4r03t7g" {
		t.Errorf("Template = %q", info.Template)
	}
	if info.Status != "running" {
		t.Errorf("Status = %q, want running",
			info.Status)
	}
}

func TestHTTPClientCreateSandboxOmitsZeroTimeout(
	t *testing.T,
) {
	var gotBody string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"sandboxID":"s1",`+
			`"clientID":"c1","templateID":"t1"}`)
	})

	c := newTestClient(t, api, nil)
	if _, err := c.CreateSandbox(
		t.Context(), "base", 0,
	); err != nil {
		t.Fatalf("CreateSandbox: %v", err)
	}
	if strings.Contains(gotBody, "timeout") {
		t.Errorf(
			"zero timeout must be omitted, body = %s",
			gotBody,
		)
	}
}

func TestHTTPClientCreateSandboxAPIError(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,`+
			`"message":"template 'nope' not found"}`)
	})

	c := newTestClient(t, api, nil)
	_, err := c.CreateSandbox(t.Context(), "nope", 60)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(
		err.Error(), "template 'nope' not found",
	) {
		t.Errorf(
			"error should carry API message, got: %v",
			err,
		)
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf(
			"error should carry status, got: %v", err,
		)
	}
}

func TestHTTPClientGetSandbox(t *testing.T) {
	var gotPath string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotPath = r.URL.Path
		fmt.Fprint(w, `{"alias":"base",`+
			`"clientID":"6532622b","cpuCount":2,`+
			`"sandboxID":"ig6tu5115actkvm15zuki",`+
			`"state":"running",`+
			`"templateID":"rki5dems9wqfm4r03t7g"}`)
	})

	c := newTestClient(t, api, nil)
	info, err := c.GetSandbox(
		t.Context(), "ig6tu5115actkvm15zuki",
	)
	if err != nil {
		t.Fatalf("GetSandbox: %v", err)
	}
	if gotPath != "/sandboxes/ig6tu5115actkvm15zuki" {
		t.Errorf("path = %q", gotPath)
	}
	if info.Status != "running" {
		t.Errorf(
			"Status = %q, want running (from state)",
			info.Status,
		)
	}
}

func TestHTTPClientGetSandboxNotFound(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,"message":`+
			`"Sandbox \"x\" doesn't exist or you `+
			`don't have access to it"}`)
	})

	c := newTestClient(t, api, nil)
	_, err := c.GetSandbox(t.Context(), "x")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("error = %v", err)
	}
}

func TestHTTPClientListSandboxes(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		fmt.Fprint(w, `[{"alias":"base",`+
			`"clientID":"c1","sandboxID":"s1",`+
			`"state":"running","templateID":"t1"}]`)
	})

	c := newTestClient(t, api, nil)
	infos, err := c.ListSandboxes(t.Context())
	if err != nil {
		t.Fatalf("ListSandboxes: %v", err)
	}
	if len(infos) != 1 || infos[0].ID != "s1" ||
		infos[0].Status != "running" {
		t.Errorf("infos = %+v", infos)
	}
}

func TestHTTPClientListSandboxesEmpty(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		fmt.Fprint(w, `[]`)
	})

	c := newTestClient(t, api, nil)
	infos, err := c.ListSandboxes(t.Context())
	if err != nil {
		t.Fatalf("ListSandboxes: %v", err)
	}
	if len(infos) != 0 {
		t.Errorf("infos = %+v, want empty", infos)
	}
}

func TestHTTPClientKillSandbox(t *testing.T) {
	var gotMethod, gotPath string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	})

	c := newTestClient(t, api, nil)
	if err := c.KillSandbox(
		t.Context(), "s1",
	); err != nil {
		t.Fatalf("KillSandbox: %v", err)
	}
	if gotMethod != http.MethodDelete ||
		gotPath != "/sandboxes/s1" {
		t.Errorf(
			"request = %s %s, want DELETE /sandboxes/s1",
			gotMethod, gotPath,
		)
	}
}

func TestHTTPClientKillSandboxNotFound(t *testing.T) {
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"code":404,"message":`+
			`"Sandbox \"s1\" doesn't exist or you `+
			`don't have access to it"}`)
	})

	c := newTestClient(t, api, nil)
	err := c.KillSandbox(t.Context(), "s1")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %v", err)
	}
}

// --- exec ------------------------------------------------------

// connectFrame builds one Connect envelope: flag byte, 4-byte
// big-endian length, JSON payload.
func connectFrame(flag byte, payload string) []byte {
	frame := make([]byte, 5, 5+len(payload))
	frame[0] = flag
	binary.BigEndian.PutUint32(
		frame[1:5], uint32(len(payload)),
	)
	return append(frame, payload...)
}

// seedClientID primes the sandbox->clientID cache so exec tests
// skip the control-plane lookup.
func seedClientID(c *HTTPClient, sandboxID string) {
	c.cacheClientID(sandboxID, "c1")
}

func TestHTTPClientExec(t *testing.T) {
	var gotPath, gotCT, gotProto string
	var gotFrame []byte
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotPath = r.URL.Path
		gotCT = r.Header.Get("Content-Type")
		gotProto = r.Header.Get(
			"Connect-Protocol-Version",
		)
		gotFrame, _ = io.ReadAll(r.Body)
		w.Header().Set(
			"Content-Type", "application/connect+json",
		)
		// Live envd stream: start, stderr, stdout, end,
		// end-of-stream. Output is base64 ("err-line\n",
		// "hello-from-e2b\n").
		w.Write(connectFrame(0,
			`{"event":{"start":{"pid":2054}}}`))
		w.Write(connectFrame(0, `{"event":{"data":`+
			`{"stderr":"ZXJyLWxpbmUK"}}}`))
		w.Write(connectFrame(0, `{"event":{"data":`+
			`{"stdout":"aGVsbG8tZnJvbS1lMmIK"}}}`))
		w.Write(connectFrame(0, `{"event":{"end":`+
			`{"exited":true, `+
			`"status":"exit status 0"}}}`))
		w.Write(connectFrame(2, `{}`))
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	stdout, stderr, err := c.Exec(
		t.Context(), "s1", "echo hello-from-e2b",
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if gotPath != "/process.Process/Start" {
		t.Errorf("path = %q", gotPath)
	}
	if gotCT != "application/connect+json" {
		t.Errorf("Content-Type = %q", gotCT)
	}
	if gotProto != "1" {
		t.Errorf("Connect-Protocol-Version = %q",
			gotProto)
	}
	if stdout != "hello-from-e2b\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if stderr != "err-line\n" {
		t.Errorf("stderr = %q", stderr)
	}

	// The request must itself be a Connect envelope wrapping the
	// shell invocation.
	if len(gotFrame) < 5 || gotFrame[0] != 0 {
		t.Fatalf("request frame = %v", gotFrame[:5])
	}
	var req struct {
		Process struct {
			Cmd  string   `json:"cmd"`
			Args []string `json:"args"`
		} `json:"process"`
	}
	if err := json.Unmarshal(
		gotFrame[5:], &req,
	); err != nil {
		t.Fatalf("request payload: %v", err)
	}
	if req.Process.Cmd != "/bin/bash" {
		t.Errorf("cmd = %q", req.Process.Cmd)
	}
	wantArgs := []string{
		"-l", "-c", "echo hello-from-e2b",
	}
	if len(req.Process.Args) != len(wantArgs) {
		t.Fatalf("args = %v", req.Process.Args)
	}
	for i, a := range wantArgs {
		if req.Process.Args[i] != a {
			t.Errorf("args[%d] = %q, want %q",
				i, req.Process.Args[i], a)
		}
	}
}

func TestHTTPClientExecNonZeroExit(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		// Live shape for `exit 3`: exitCode only appears when
		// non-zero.
		w.Write(connectFrame(0,
			`{"event":{"start":{"pid":2056}}}`))
		w.Write(connectFrame(0, `{"event":{"data":`+
			`{"stdout":"cGFydGlhbAo="}}}`))
		w.Write(connectFrame(0, `{"event":{"end":`+
			`{"exitCode":3, "exited":true, `+
			`"status":"exit status 3", `+
			`"error":"exit status 3"}}}`))
		w.Write(connectFrame(2, `{}`))
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	stdout, _, err := c.Exec(t.Context(), "s1", "exit 3")
	if err == nil {
		t.Fatal("expected error for exit 3")
	}
	if !strings.Contains(err.Error(), "3") {
		t.Errorf(
			"error should carry exit code, got: %v", err,
		)
	}
	if stdout != "partial\n" {
		t.Errorf(
			"partial stdout must survive, got %q",
			stdout,
		)
	}
}

func TestHTTPClientExecRPCError(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.Write(connectFrame(2, `{"error":`+
			`{"code":"invalid_argument",`+
			`"message":"process config is required"}}`))
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	_, _, err := c.Exec(t.Context(), "s1", "true")
	if err == nil {
		t.Fatal("expected rpc error")
	}
	if !strings.Contains(
		err.Error(), "process config is required",
	) {
		t.Errorf("error = %v", err)
	}
}

func TestHTTPClientExecStreamWithoutEnd(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.Write(connectFrame(0,
			`{"event":{"start":{"pid":1}}}`))
		w.Write(connectFrame(2, `{}`))
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	if _, _, err := c.Exec(
		t.Context(), "s1", "true",
	); err == nil {
		t.Fatal("expected error for missing end event")
	}
}

func TestHTTPClientExecResolvesClientIDViaGet(
	t *testing.T,
) {
	var apiCalls []string
	api := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		apiCalls = append(
			apiCalls, r.Method+" "+r.URL.Path,
		)
		fmt.Fprint(w, `{"sandboxID":"s1",`+
			`"clientID":"c1","templateID":"t1",`+
			`"state":"running"}`)
	})
	envdCalls := 0
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		envdCalls++
		w.Write(connectFrame(0, `{"event":{"end":`+
			`{"exited":true, `+
			`"status":"exit status 0"}}}`))
		w.Write(connectFrame(2, `{}`))
	})

	c := newTestClient(t, api, envd)
	// No seeding: the client must look the sandbox up first,
	// and only once across repeated execs.
	for i := 0; i < 2; i++ {
		if _, _, err := c.Exec(
			t.Context(), "s1", "true",
		); err != nil {
			t.Fatalf("Exec #%d: %v", i+1, err)
		}
	}
	if len(apiCalls) != 1 ||
		apiCalls[0] != "GET /sandboxes/s1" {
		t.Errorf("api calls = %v, want one GET",
			apiCalls)
	}
	if envdCalls != 2 {
		t.Errorf("envd calls = %d, want 2", envdCalls)
	}
}

// --- files -----------------------------------------------------

func TestHTTPClientUpload(t *testing.T) {
	var gotQuery string
	var gotContent []byte
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		gotQuery = r.URL.RawQuery
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotContent, _ = io.ReadAll(f)
		// Live envd response shape.
		fmt.Fprint(w, `[{"name":"probe.txt",`+
			`"path":"/tmp/probe.txt","type":"file"}]`)
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	if err := c.Upload(
		t.Context(), "s1", "/tmp/probe.txt",
		[]byte("hello-upload\n"),
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if !strings.Contains(
		gotQuery, "path=%2Ftmp%2Fprobe.txt",
	) || !strings.Contains(gotQuery, "username=user") {
		t.Errorf("query = %q", gotQuery)
	}
	if string(gotContent) != "hello-upload\n" {
		t.Errorf("content = %q", gotContent)
	}
}

func TestHTTPClientUploadError(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"code":400,`+
			`"message":"path is required"}`)
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	if err := c.Upload(
		t.Context(), "s1", "/tmp/x", []byte("x"),
	); err == nil {
		t.Fatal("expected error")
	}
}

func TestHTTPClientDownload(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		if r.URL.Query().Get("path") !=
			"/etc/hostname" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, "e2b.local")
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	data, err := c.Download(
		t.Context(), "s1", "/etc/hostname",
	)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if string(data) != "e2b.local" {
		t.Errorf("data = %q", data)
	}
}

func TestHTTPClientDownloadError(t *testing.T) {
	envd := http.HandlerFunc(func(
		w http.ResponseWriter, r *http.Request,
	) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, "file not found")
	})

	c := newTestClient(t, http.NotFoundHandler(), envd)
	seedClientID(c, "s1")

	if _, err := c.Download(
		t.Context(), "s1", "/nope",
	); err == nil {
		t.Fatal("expected error")
	}
}
