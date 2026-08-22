package e2b

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
)

// The production wiring, verified against the live service:
//
// Control plane (api.e2b.dev, auth via X-API-Key header):
//
//	POST   /sandboxes        create  -> 201 {sandboxID, clientID, templateID, ...}
//	GET    /sandboxes        list    -> 200 [{..., state}, ...]
//	GET    /sandboxes/{id}   get     -> 200 {..., state}
//	DELETE /sandboxes/{id}   kill    -> 204
//
// Errors come back as {"code": <int>, "message": <string>}.
//
// Data plane: each sandbox runs an envd daemon reachable at
// https://49983-{sandboxID}-{clientID}.e2b.app. Exec speaks the
// Connect RPC protocol with the JSON codec (process.Process/Start,
// enveloped frames); files move over plain REST (/files).
const (
	defaultBaseURL     = "https://api.e2b.dev"
	defaultEnvdPattern = "https://49983-%s-%s.e2b.app"

	// defaultUser is the login user inside E2B sandboxes; envd's
	// /files endpoints resolve relative paths against its home.
	defaultUser = "user"
)

// Compile-time check.
var _ E2BClient = (*HTTPClient)(nil)

// HTTPOption configures an HTTPClient.
type HTTPOption func(*HTTPClient)

// WithBaseURL overrides the control-plane base URL
// (httptest servers, self-hosted E2B).
func WithBaseURL(u string) HTTPOption {
	return func(c *HTTPClient) { c.baseURL = u }
}

// WithEnvdURL overrides how the per-sandbox envd base URL is
// derived (httptest servers, self-hosted E2B).
func WithEnvdURL(
	f func(sandboxID, clientID string) string,
) HTTPOption {
	return func(c *HTTPClient) { c.envdURL = f }
}

// WithHTTPDoer overrides the underlying *http.Client.
func WithHTTPDoer(hc *http.Client) HTTPOption {
	return func(c *HTTPClient) { c.hc = hc }
}

// HTTPClient is the production E2BClient. Sandbox lifecycle goes
// through the control-plane REST API; Exec/Upload/Download go
// straight to the sandbox's envd daemon.
type HTTPClient struct {
	apiKey  string
	baseURL string
	envdURL func(sandboxID, clientID string) string
	hc      *http.Client

	// envd URLs need the clientID, which only the control plane
	// knows; cache it per sandbox so repeated Execs don't pay an
	// extra GET each.
	mu        sync.Mutex
	clientIDs map[string]string
}

// NewHTTPClient creates a production E2B client authenticating
// with the given API key.
func NewHTTPClient(
	apiKey string, opts ...HTTPOption,
) (*HTTPClient, error) {
	if apiKey == "" {
		return nil, fmt.Errorf(
			"e2b: API key must not be empty",
		)
	}
	c := &HTTPClient{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		envdURL: func(sandboxID, clientID string) string {
			return fmt.Sprintf(
				defaultEnvdPattern, sandboxID, clientID,
			)
		},
		hc: &http.Client{},
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// wireSandbox is the control-plane sandbox representation. Create
// responses omit state; get/list include it.
type wireSandbox struct {
	SandboxID  string `json:"sandboxID"`
	ClientID   string `json:"clientID"`
	TemplateID string `json:"templateID"`
	State      string `json:"state"`
}

// wireError is the control-plane error body.
type wireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *HTTPClient) CreateSandbox(
	ctx context.Context,
	template string,
	timeoutSec int,
) (*SandboxInfo, error) {
	body, err := json.Marshal(struct {
		TemplateID string `json:"templateID"`
		Timeout    int    `json:"timeout,omitempty"`
	}{TemplateID: template, Timeout: timeoutSec})
	if err != nil {
		return nil, fmt.Errorf(
			"e2b: encode create request: %w", err,
		)
	}

	var sbx wireSandbox
	if err := c.api(
		ctx, http.MethodPost, "/sandboxes", body, &sbx,
	); err != nil {
		return nil, err
	}

	c.cacheClientID(sbx.SandboxID, sbx.ClientID)
	// Create responses carry no state field; a 201 means the
	// sandbox is up.
	return &SandboxInfo{
		ID:       sbx.SandboxID,
		Template: sbx.TemplateID,
		Status:   "running",
	}, nil
}

func (c *HTTPClient) KillSandbox(
	ctx context.Context,
	sandboxID string,
) error {
	if err := c.api(
		ctx, http.MethodDelete,
		"/sandboxes/"+url.PathEscape(sandboxID),
		nil, nil,
	); err != nil {
		return err
	}
	c.mu.Lock()
	delete(c.clientIDs, sandboxID)
	c.mu.Unlock()
	return nil
}

func (c *HTTPClient) GetSandbox(
	ctx context.Context,
	sandboxID string,
) (*SandboxInfo, error) {
	var sbx wireSandbox
	if err := c.api(
		ctx, http.MethodGet,
		"/sandboxes/"+url.PathEscape(sandboxID),
		nil, &sbx,
	); err != nil {
		return nil, err
	}
	c.cacheClientID(sbx.SandboxID, sbx.ClientID)
	return &SandboxInfo{
		ID:       sbx.SandboxID,
		Template: sbx.TemplateID,
		Status:   sbx.State,
	}, nil
}

func (c *HTTPClient) ListSandboxes(
	ctx context.Context,
) ([]SandboxInfo, error) {
	var sbxs []wireSandbox
	if err := c.api(
		ctx, http.MethodGet, "/sandboxes", nil, &sbxs,
	); err != nil {
		return nil, err
	}
	infos := make([]SandboxInfo, 0, len(sbxs))
	for _, sbx := range sbxs {
		c.cacheClientID(sbx.SandboxID, sbx.ClientID)
		infos = append(infos, SandboxInfo{
			ID:       sbx.SandboxID,
			Template: sbx.TemplateID,
			Status:   sbx.State,
		})
	}
	return infos, nil
}

// api performs one control-plane call, decoding a 2xx body into
// out (when non-nil) and non-2xx {code,message} bodies into an
// error.
func (c *HTTPClient) api(
	ctx context.Context,
	method, path string,
	body []byte,
	out any,
) error {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(
		ctx, method, c.baseURL+path, rdr,
	)
	if err != nil {
		return fmt.Errorf(
			"e2b: build %s %s: %w", method, path, err,
		)
	}
	req.Header.Set("X-API-Key", c.apiKey)
	if body != nil {
		req.Header.Set(
			"Content-Type", "application/json",
		)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf(
			"e2b: %s %s: %w", method, path, err,
		)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apiError(method, path, resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(
		resp.Body,
	).Decode(out); err != nil {
		return fmt.Errorf(
			"e2b: decode %s %s response: %w",
			method, path, err,
		)
	}
	return nil
}

// apiError turns a non-2xx control-plane response into an error,
// preferring the API's own {code,message} body.
func apiError(
	method, path string, resp *http.Response,
) error {
	raw, _ := io.ReadAll(
		io.LimitReader(resp.Body, 4096),
	)
	var we wireError
	if err := json.Unmarshal(raw, &we); err == nil &&
		we.Message != "" {
		return fmt.Errorf(
			"e2b: %s %s: status %d: %s",
			method, path, resp.StatusCode, we.Message,
		)
	}
	return fmt.Errorf(
		"e2b: %s %s: status %d: %s",
		method, path, resp.StatusCode,
		bytes.TrimSpace(raw),
	)
}

// envdBase resolves the sandbox's envd base URL, fetching the
// clientID from the control plane on cache miss.
func (c *HTTPClient) envdBase(
	ctx context.Context, sandboxID string,
) (string, error) {
	c.mu.Lock()
	clientID, ok := c.clientIDs[sandboxID]
	c.mu.Unlock()
	if !ok {
		if _, err := c.GetSandbox(
			ctx, sandboxID,
		); err != nil {
			return "", fmt.Errorf(
				"e2b: resolve sandbox host: %w", err,
			)
		}
		c.mu.Lock()
		clientID = c.clientIDs[sandboxID]
		c.mu.Unlock()
	}
	return c.envdURL(sandboxID, clientID), nil
}

func (c *HTTPClient) cacheClientID(
	sandboxID, clientID string,
) {
	if sandboxID == "" || clientID == "" {
		return
	}
	c.mu.Lock()
	if c.clientIDs == nil {
		c.clientIDs = make(map[string]string)
	}
	c.clientIDs[sandboxID] = clientID
	c.mu.Unlock()
}

// --- exec: Connect RPC (JSON codec) against envd ---------------

// execEvent is one process.Process/Start stream message. Stdout
// and stderr arrive base64-encoded, which encoding/json decodes
// straight into []byte.
type execEvent struct {
	Event struct {
		Data *struct {
			Stdout []byte `json:"stdout"`
			Stderr []byte `json:"stderr"`
		} `json:"data"`
		End *struct {
			ExitCode int    `json:"exitCode"`
			Exited   bool   `json:"exited"`
			Status   string `json:"status"`
		} `json:"end"`
	} `json:"event"`
}

// connectEOS is the end-of-stream frame; a populated error means
// the RPC itself failed.
type connectEOS struct {
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// eosFlag marks the Connect end-of-stream envelope.
const eosFlag = 0x02

func (c *HTTPClient) Exec(
	ctx context.Context,
	sandboxID string,
	cmd string,
) (string, string, error) {
	base, err := c.envdBase(ctx, sandboxID)
	if err != nil {
		return "", "", err
	}

	msg, err := json.Marshal(map[string]any{
		"process": map[string]any{
			"cmd":  "/bin/bash",
			"args": []string{"-l", "-c", cmd},
			"envs": map[string]string{},
		},
	})
	if err != nil {
		return "", "", fmt.Errorf(
			"e2b: encode exec request: %w", err,
		)
	}

	// Connect envelope: 1 flag byte + 4-byte big-endian length,
	// then the JSON message.
	frame := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(
		frame[1:5], uint32(len(msg)),
	)
	frame = append(frame, msg...)

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		base+"/process.Process/Start",
		bytes.NewReader(frame),
	)
	if err != nil {
		return "", "", fmt.Errorf(
			"e2b: build exec request: %w", err,
		)
	}
	req.Header.Set(
		"Content-Type", "application/connect+json",
	)
	req.Header.Set("Connect-Protocol-Version", "1")

	resp, err := c.hc.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("e2b: exec: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(
			io.LimitReader(resp.Body, 4096),
		)
		return "", "", fmt.Errorf(
			"e2b: exec: status %d: %s",
			resp.StatusCode, bytes.TrimSpace(raw),
		)
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", fmt.Errorf(
			"e2b: exec: read stream: %w", err,
		)
	}

	var stdout, stderr bytes.Buffer
	exitCode := 0
	sawEnd := false
	for len(raw) >= 5 {
		flag := raw[0]
		n := binary.BigEndian.Uint32(raw[1:5])
		if uint32(len(raw)-5) < n {
			return "", "", fmt.Errorf(
				"e2b: exec: truncated stream frame",
			)
		}
		payload := raw[5 : 5+n]
		raw = raw[5+n:]

		if flag&eosFlag != 0 {
			var eos connectEOS
			if err := json.Unmarshal(
				payload, &eos,
			); err == nil && eos.Error != nil {
				return stdout.String(),
					stderr.String(),
					fmt.Errorf(
						"e2b: exec: rpc %s: %s",
						eos.Error.Code,
						eos.Error.Message,
					)
			}
			break
		}

		var ev execEvent
		if err := json.Unmarshal(
			payload, &ev,
		); err != nil {
			return "", "", fmt.Errorf(
				"e2b: exec: decode event: %w", err,
			)
		}
		if d := ev.Event.Data; d != nil {
			stdout.Write(d.Stdout)
			stderr.Write(d.Stderr)
		}
		if e := ev.Event.End; e != nil {
			sawEnd = true
			exitCode = e.ExitCode
		}
	}

	if !sawEnd {
		return stdout.String(), stderr.String(),
			fmt.Errorf(
				"e2b: exec: stream ended without exit",
			)
	}
	if exitCode != 0 {
		return stdout.String(), stderr.String(),
			fmt.Errorf(
				"e2b: exec: command exited %d", exitCode,
			)
	}
	return stdout.String(), stderr.String(), nil
}

// --- files: envd REST ------------------------------------------

func (c *HTTPClient) filesURL(
	base, path string,
) string {
	q := url.Values{}
	q.Set("path", path)
	q.Set("username", defaultUser)
	return base + "/files?" + q.Encode()
}

func (c *HTTPClient) Upload(
	ctx context.Context,
	sandboxID string,
	path string,
	data []byte,
) error {
	base, err := c.envdBase(ctx, sandboxID)
	if err != nil {
		return err
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(
		"file", filepath.Base(path),
	)
	if err != nil {
		return fmt.Errorf(
			"e2b: upload: build form: %w", err,
		)
	}
	if _, err := fw.Write(data); err != nil {
		return fmt.Errorf(
			"e2b: upload: write form: %w", err,
		)
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf(
			"e2b: upload: close form: %w", err,
		)
	}

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		c.filesURL(base, path), &body,
	)
	if err != nil {
		return fmt.Errorf(
			"e2b: build upload request: %w", err,
		)
	}
	req.Header.Set(
		"Content-Type", mw.FormDataContentType(),
	)

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("e2b: upload: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(
			io.LimitReader(resp.Body, 4096),
		)
		return fmt.Errorf(
			"e2b: upload %s: status %d: %s",
			path, resp.StatusCode,
			bytes.TrimSpace(raw),
		)
	}
	return nil
}

func (c *HTTPClient) Download(
	ctx context.Context,
	sandboxID string,
	path string,
) ([]byte, error) {
	base, err := c.envdBase(ctx, sandboxID)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet,
		c.filesURL(base, path), nil,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"e2b: build download request: %w", err,
		)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf(
			"e2b: download: %w", err,
		)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(
			io.LimitReader(resp.Body, 4096),
		)
		return nil, fmt.Errorf(
			"e2b: download %s: status %d: %s",
			path, resp.StatusCode,
			bytes.TrimSpace(raw),
		)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf(
			"e2b: download %s: read body: %w",
			path, err,
		)
	}
	return data, nil
}
